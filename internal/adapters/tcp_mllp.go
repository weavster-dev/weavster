package adapters

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"time"

	"github.com/weavster-dev/weavster/internal/codecs"
)

// MLLP framing delimiters (minimal lower-layer protocol, spec §8 TCP MLLP).
const mllpStart = 0x0B // VT

var mllpEnd = []byte{0x1C, 0x0D} // FS CR

// readMLLPFrame reads one MLLP frame from r (leading start byte through the
// FS CR terminator). The body is buffered up to max bytes (the default
// limit when max is not positive); a larger frame stops the read at the
// limit with ErrMessageTooLarge, leaving the rest of the frame unread.
func readMLLPFrame(r io.Reader, max int) ([]byte, error) {
	if max <= 0 {
		max = DefaultMaxMessageBytes
	}
	var buf bytes.Buffer
	start := make([]byte, 1)
	if _, err := io.ReadFull(r, start); err != nil {
		return nil, err
	}
	if start[0] != mllpStart {
		return nil, io.ErrUnexpectedEOF
	}
	appendBody := func(b byte) error {
		if buf.Len() >= max {
			return ErrMessageTooLarge
		}
		buf.WriteByte(b)
		return nil
	}
	one := make([]byte, 1)
	for {
		if _, err := io.ReadFull(r, one); err != nil {
			return nil, err
		}
		if one[0] == mllpEnd[0] {
			if _, err := io.ReadFull(r, one); err != nil {
				return nil, err
			}
			if one[0] == mllpEnd[1] {
				return buf.Bytes(), nil
			}
			// Not a terminator: keep the bytes.
			if err := appendBody(mllpEnd[0]); err != nil {
				return nil, err
			}
			if err := appendBody(one[0]); err != nil {
				return nil, err
			}
			continue
		}
		if err := appendBody(one[0]); err != nil {
			return nil, err
		}
	}
}

// MLLPSinkTimeout bounds one delivery (connect, send, and the ACK) unless
// NewMLLPSinkWith sets another bound.
const MLLPSinkTimeout = 30 * time.Second

// maxACKBytes bounds the reply an MLLP sink reads.
const maxACKBytes = 1 << 20

// MLLPSink delivers HL7 v2 messages over TCP with MLLP framing and checks
// the receiver's ACK (#107 D-64). Each delivery uses its own connection, so
// a dropped connection never affects the next one.
type MLLPSink struct {
	addr    string
	timeout time.Duration
	dialer  func(ctx context.Context, addr string) (net.Conn, error)
	framing MLLPFraming
	noACK   bool
}

// NewMLLPSink returns an MLLP sink for addr with the default timeout.
func NewMLLPSink(addr string) *MLLPSink { return NewMLLPSinkWith(addr, 0) }

// NewMLLPSinkWith returns an MLLP sink for addr whose deliveries take at
// most timeout (MLLPSinkTimeout when not positive).
func NewMLLPSinkWith(addr string, timeout time.Duration) *MLLPSink {
	if timeout <= 0 {
		timeout = MLLPSinkTimeout
	}
	return &MLLPSink{addr: addr, timeout: timeout, dialer: func(ctx context.Context, addr string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", addr)
	}}
}

// NewMLLPSinkTLS returns an MLLP sink for addr that connects over TLS with
// cfg; deliveries take at most timeout, as for NewMLLPSinkWith.
func NewMLLPSinkTLS(addr string, timeout time.Duration, cfg *tls.Config) *MLLPSink {
	s := NewMLLPSinkWith(addr, timeout)
	s.dialer = func(ctx context.Context, addr string) (net.Conn, error) {
		d := tls.Dialer{Config: cfg}
		return d.DialContext(ctx, "tcp", addr) // includes the handshake
	}
	return s
}

// WithMode sets the sink's framing (zero: MLLP's) and whether it waits for
// an ACK; with noACK a message is delivered once it is written.
func (s *MLLPSink) WithMode(framing MLLPFraming, noACK bool) *MLLPSink {
	s.framing, s.noACK = framing, noACK
	return s
}

func (s *MLLPSink) Name() string { return "tcp" }

// Write sends m and waits for its ACK: AA or CA delivers it; any other code,
// a reply that is not an ACK, an ACK for another control id, or no reply
// in time is an error. Errors name the ACK code, never message content.
// Without ACKs (WithMode), m is delivered once it is written.
func (s *MLLPSink) Write(ctx context.Context, m Message) error {
	framing := s.framing.orDefault()
	if bytes.Contains(m.Body, framing.End) || bytes.IndexByte(m.Body, framing.Start) >= 0 {
		return fmt.Errorf("mllp: the message contains the frame's start byte (%02X) or end bytes (%X) and cannot be framed", framing.Start, framing.End)
	}
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	conn, err := s.dialer(ctx, s.addr)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	// A cancelled caller stops a blocked write or ACK read at once.
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()
	if _, err := conn.Write(framing.wrap(m.Body)); err != nil {
		return err
	}
	if s.noACK {
		drain(ctx, conn)
		return nil
	}
	reply, err := readFramed(bufio.NewReader(conn), maxACKBytes, framing)
	switch {
	case err == nil:
	case errors.Is(err, ErrMLLPFrameTooLarge):
		return WithCode("mllp:ack-too-large", fmt.Errorf("mllp: the reply is larger than %d bytes", maxACKBytes))
	case ctx.Err() != nil && !errors.Is(ctx.Err(), context.DeadlineExceeded):
		return fmt.Errorf("mllp: no ACK: %w", ctx.Err()) // the caller cancelled: no code
	case ErrorCode(err) != "":
		return fmt.Errorf("mllp: no ACK: %w", err) // a network failure: classified as such
	default:
		return WithCode("mllp:no-ack", fmt.Errorf("mllp: no ACK: %w", err))
	}
	code, acked, ok := codecs.ParseHL7ACK(reply)
	switch {
	case !ok:
		return WithCode("mllp:not-an-ack", errors.New("mllp: the reply is not an HL7 ACK"))
	case code == codecs.AckApplicationError || code == codecs.AckCommitError:
		return WithCode("mllp:"+code, fmt.Errorf("mllp: ACK %s (application error)", code))
	case code == codecs.AckApplicationReject || code == codecs.AckCommitReject:
		return WithCode("mllp:"+code, fmt.Errorf("mllp: ACK %s (application reject)", code))
	case code != codecs.AckApplicationAccept && code != codecs.AckCommitAccept:
		return WithCode("mllp:unknown-code", fmt.Errorf("mllp: ACK with an unknown code %q", code[:min(len(code), 8)])) // bounded: from the receiver
	case acked != codecs.HL7ControlID(m.Body):
		// An accept counts only for this message.
		return WithCode("mllp:wrong-message", errors.New("mllp: the ACK is for another message (MSA-2 does not match MSH-10)"))
	}
	return nil
}

// noACKDrain bounds how long a sink without ACKs waits for the receiver
// to close after the message was sent.
const noACKDrain = time.Second

// drain ends the sending side of conn and reads what the receiver still
// sends for a moment (never past ctx's deadline, and not at all once ctx
// is done), so closing conn does not reset it (a reset can drop data not
// yet sent).
func drain(ctx context.Context, conn net.Conn) {
	if cw, ok := conn.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
	deadline := time.Now().Add(noACKDrain)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetReadDeadline(deadline)
	if ctx.Err() != nil { // the cancel's deadline may have been replaced
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(conn, maxACKBytes))
}

func (s *MLLPSink) Close() error { return nil }

// MLLPSource accepts TCP connections and reads MLLP-framed messages.
type MLLPSource struct {
	listener net.Listener
	conn     net.Conn
	maxFrame int
}

// ListenMLLP binds an MLLP source on addr.
func ListenMLLP(addr string) (*MLLPSource, error) {
	return ListenMLLPWith(addr, 0)
}

// ListenMLLPWith binds an MLLP source on addr accepting frames up to
// maxFrame body bytes (DefaultMaxMessageBytes when not positive). A
// larger frame closes the connection.
func ListenMLLPWith(addr string, maxFrame int) (*MLLPSource, error) {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	if maxFrame <= 0 {
		maxFrame = DefaultMaxMessageBytes
	}
	return &MLLPSource{listener: l, maxFrame: maxFrame}, nil
}

// Addr returns the bound address.
func (s *MLLPSource) Addr() net.Addr { return s.listener.Addr() }

func (s *MLLPSource) Name() string { return "tcp" }

// Read accepts a connection (lazily) and reads one MLLP frame.
func (s *MLLPSource) Read(ctx context.Context) (Message, error) {
	if s.conn == nil {
		conn, err := s.listener.Accept()
		if err != nil {
			return Message{}, err
		}
		s.conn = conn
	}
	body, err := readMLLPFrame(s.conn, s.maxFrame)
	if err != nil {
		if errors.Is(err, ErrMessageTooLarge) {
			// The frame was abandoned mid-stream, so the byte
			// position is unrecoverable; reset the connection
			// and accept a fresh one on the next Read.
			_ = s.conn.Close()
			s.conn = nil
		}
		return Message{}, err
	}
	return Message{Body: body}, nil
}

func (s *MLLPSource) Close() error {
	if s.conn != nil {
		_ = s.conn.Close()
	}
	return s.listener.Close()
}
