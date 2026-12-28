// Package network says which failures to reach GitHub are the network's, and tries again what failed for one.
package network

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Waits is how long Retry waits before each try after the first, so it tries once more than waits there are. Tests
// shorten them.
var Waits = []time.Duration{time.Second, 3 * time.Second, 9 * time.Second}

// Retry runs try, which says whether it failed for the network, until it does not or Waits ends, and returns how many
// times it ran. It stops as soon as ctx ends, and when ctx leaves no time to wait for another try.
func Retry(ctx context.Context, try func() (failed bool)) int {
	for n := 1; ; n++ {
		if !try() || n > len(Waits) || ctx.Err() != nil {
			return n
		}
		wait := Waits[n-1]
		if end, ok := ctx.Deadline(); ok && time.Until(end) <= wait {
			return n
		}
		select {
		case <-ctx.Done():
			return n
		case <-time.After(wait):
		}
	}
}

// Tried is err saying how many times what failed was tried, when it was more than once.
func Tried(times int, err error) error {
	if err == nil || times < 2 {
		return err
	}
	return fmt.Errorf("%w (tried %d times)", err, times)
}

// Failed says whether err, of a request over HTTP, is the network's: no connection, no name, no time or a connection
// cut. An answer is judged by FailedStatus, and git by FailedGit.
func Failed(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	var timed net.Error
	switch {
	case Unsent(err), errors.As(err, &timed) && timed.Timeout(), errors.As(err, new(*net.OpError)),
		errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, net.ErrClosed),
		errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, syscall.EPIPE):
		return true
	}
	// What net/http says of a connection cut under HTTP/2 has no type to look for.
	return says(err.Error(), "http2: server sent goaway", "http2: client connection lost", "stream error: stream id",
		"server closed idle connection")
}

// Unsent says whether err, of a request over HTTP, is the network's from before the request left, so that sending it
// again cannot do twice what it asks for.
func Unsent(err error) bool {
	var op *net.OpError
	return errors.As(err, new(*net.DNSError)) || errors.As(err, &op) && op.Op == "dial"
}

// Unsure is the error of a request that changes something and whose answer was lost: what it asked for may be done.
type Unsure struct{ Err error }

func (u Unsure) Error() string { return u.Err.Error() }
func (u Unsure) Unwrap() error { return u.Err }

// FailedStatus says whether an answer over HTTP with status is the server's passing trouble, which counts as the
// network's: any 5xx, or 429.
func FailedStatus(status int) bool {
	return status >= 500 && status <= 599 || status == http.StatusTooManyRequests
}

// gitStatus is the status of the answer git failed on, as "The requested URL returned error: 502" or "RPC failed;
// HTTP 502".
var gitStatus = regexp.MustCompile(`(?:returned error: |RPC failed; HTTP )(\d{3})\b`)

// FailedGit says whether git, run with its messages in English, failed for the network, from what it printed.
func FailedGit(printed string) bool {
	var own []string
	for _, line := range strings.Split(printed, "\n") {
		// The other side's words, such as a hook's, are its answer.
		if !strings.HasPrefix(line, "remote:") {
			own = append(own, line)
		}
	}
	said := strings.Join(own, "\n")
	if says(said, "rejected]", "permission denied", "repository not found", "authentication failed") {
		return false
	}
	if m := gitStatus.FindStringSubmatch(said); m != nil {
		status, _ := strconv.Atoi(m[1])
		return FailedStatus(status)
	}
	return says(said,
		"could not resolve", "couldn't resolve", "temporary failure in name resolution", "name or service not known",
		"failed to connect", "couldn't connect", "could not connect", "unable to connect",
		"connection refused", "network is unreachable", "network is down", "no route to host",
		"timed out", "timeout was reached", "operation too slow",
		"connection reset", "connection was reset", "connection closed", "broken pipe", "empty reply from server",
		"ssl_error_syscall", "unexpected eof", "non-properly terminated", "recv failure", "send failure",
		"http/2 stream", "http2 framing layer", "transfer closed with",
		"hung up unexpectedly", "early eof", "unexpected disconnect", "remote failed to report status")
}

func says(text string, any ...string) bool {
	text = strings.ToLower(text)
	for _, s := range any {
		if strings.Contains(text, s) {
			return true
		}
	}
	return false
}
