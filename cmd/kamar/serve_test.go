package main

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

func TestListenWaitsForAPortInUse(t *testing.T) {
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := held.Addr().String()
	go func() {
		time.Sleep(1500 * time.Millisecond)
		held.Close()
	}()
	var said []string
	ln, err := listenRetrying(context.Background(), addr, 10*time.Second, func(s string) { said = append(said, s) })
	if err != nil {
		t.Fatalf("listen once the port is free: %v", err)
	}
	ln.Close()
	if len(said) != 1 || !strings.Contains(said[0], "in use") {
		t.Errorf("said %q", said)
	}
}

func TestListenGivesUpOnAPortStillInUse(t *testing.T) {
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	start := time.Now()
	if _, err := listenRetrying(context.Background(), held.Addr().String(), 1500*time.Millisecond, func(string) {}); err == nil {
		t.Fatal("it listened at a port in use")
	}
	if d := time.Since(start); d < time.Second || d > 5*time.Second {
		t.Errorf("it gave up after %s", d)
	}
}
