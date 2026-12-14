package adapters

import (
	"bytes"
	"context"
	"errors"
	"net"
	"testing"
)

func TestMLLPFrameLimits(t *testing.T) {
	valid := MLLPFraming{}.wrap([]byte("hello"))
	body, err := readMLLPFrame(bytes.NewReader(valid), 10)
	if err != nil || string(body) != "hello" {
		t.Fatalf("valid frame failed: %v, %q", err, body)
	}

	limitFrame := MLLPFraming{}.wrap(make([]byte, 10))
	if _, err := readMLLPFrame(bytes.NewReader(limitFrame), 10); err != nil {
		t.Fatalf("frame at limit should pass, got %v", err)
	}

	over := MLLPFraming{}.wrap(make([]byte, 11))
	if _, err := readMLLPFrame(bytes.NewReader(over), 10); !errors.Is(err, ErrMessageTooLarge) {
		t.Fatalf("expected ErrMessageTooLarge, got %v", err)
	}

	noTerm := append([]byte{mllpStart}, []byte("hello")...)
	if _, err := readMLLPFrame(bytes.NewReader(noTerm), 1024); err == nil {
		t.Fatalf("expected error for missing terminator")
	}
}

func TestMLLPSourceTooLargeResetsConnection(t *testing.T) {
	src, err := ListenMLLPWith("127.0.0.1:0", 10)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = src.Close() }()

	conn, err := net.Dial("tcp", src.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()

	if _, err := conn.Write(MLLPFraming{}.wrap(make([]byte, 20))); err != nil {
		t.Fatal(err)
	}

	if _, err := src.Read(context.Background()); !errors.Is(err, ErrMessageTooLarge) {
		t.Fatalf("expected ErrMessageTooLarge, got %v", err)
	}

	conn2, err := net.Dial("tcp", src.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn2.Close() }()

	if _, err := conn2.Write(MLLPFraming{}.wrap([]byte("ok"))); err != nil {
		t.Fatal(err)
	}

	msg, err := src.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if string(msg.Body) != "ok" {
		t.Fatalf("expected ok, got %q", msg.Body)
	}
}
