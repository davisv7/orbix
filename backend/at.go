// Native AT-command transport against the QCOM shared-memory modem
// channel (/dev/smd7 on MDM9x07). The channel is opened O_RDWR as a
// single fd so the request echo and response arrive on the same reader
// -- the way the SMD AT driver expects.
//
// We use blocking reads in a goroutine and close the fd from the
// parent when the deadline hits; that's the only cleanup primitive
// SMD char devices respect reliably (SetReadDeadline silently no-ops).
package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
)

var (
	atMu     sync.Mutex // one transaction at a time, period
	atDevice = "/dev/smd7"
)

// openATDevice retries briefly to work around EAGAIN from the SMD
// driver when another transaction (QCMAP, atfwd_daemon, ourselves)
// has only just released the channel.
func openATDevice() (*os.File, error) {
	var lastErr error
	for i := 0; i < 20; i++ {
		f, err := os.OpenFile(atDevice, os.O_RDWR|syscall.O_NOCTTY, 0)
		if err == nil { return f, nil }
		lastErr = err
		if errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EBUSY) {
			time.Sleep(50 * time.Millisecond); continue
		}
		return nil, err
	}
	return nil, lastErr
}

func atRun(cmd string, timeout time.Duration) (string, error) {
	raw, err := atRunRaw(cmd, timeout)
	if err != nil { return raw, err }
	return atStripEcho(raw, prepareCmd(cmd)), nil
}

func atRunRaw(cmd string, timeout time.Duration) (string, error) {
	atMu.Lock(); defer atMu.Unlock()
	cmd = prepareCmd(cmd)
	if cmd == "" { return "", errors.New("empty command") }
	f, err := openATDevice()
	if err != nil { return "", err }
	return doATTransaction(f, cmd+"\r", timeout, nil)
}

// atSendMessage: two-stage AT+CMGS. Send header, wait for "> " prompt,
// then write body + Ctrl-Z and wait for the +CMGS: <ref> acknowledgment.
func atSendMessage(to, body string, timeout time.Duration) (string, error) {
	atMu.Lock(); defer atMu.Unlock()
	f, err := openATDevice()
	if err != nil { return "", err }
	defer f.Close()
	promptMatch := func(buf []byte) bool { return bytes.Contains(buf, []byte("> ")) }
	if _, err := transactOn(f, `AT+CMGS="`+to+`"`+"\r", timeout/2, promptMatch); err != nil {
		return "", fmt.Errorf("prompt: %w", err)
	}
	payload := append([]byte(body), 0x1a)
	return transactOn(f, string(payload), timeout, nil)
}

// doATTransaction is the single-fd single-command entry: opens the fd,
// drains stale, writes payload, reads until complete.
func doATTransaction(f *os.File, payload string, timeout time.Duration, matchFn func([]byte) bool) (string, error) {
	defer f.Close()
	return transactOn(f, payload, timeout, matchFn)
}

// transactOn assumes f is already open and the caller closes it. Used
// for multi-step transactions like CMGS where we need a sticky fd.
// We don't drain stale bytes: a background goroutine doing blocking
// Read would eat our next response, and the Read-goroutine below
// handles arbitrary preamble by scanning for the OK/ERROR terminator.
func transactOn(f *os.File, payload string, timeout time.Duration, matchFn func([]byte) bool) (string, error) {
	if _, err := f.Write([]byte(payload)); err != nil { return "", err }

	// Read in a goroutine; close the fd on timeout to unblock it.
	type result struct{ data string; err error }
	ch := make(chan result, 1)
	go func() {
		var buf bytes.Buffer
		rd := make([]byte, 1024)
		for {
			n, err := f.Read(rd)
			if n > 0 { buf.Write(rd[:n]) }
			if matchFn != nil {
				if matchFn(buf.Bytes()) { ch <- result{strings.TrimSpace(buf.String()), nil}; return }
			} else if n > 0 && atIsComplete(buf.Bytes()) {
				ch <- result{strings.TrimSpace(buf.String()), nil}; return
			}
			if err != nil {
				ch <- result{strings.TrimSpace(buf.String()), err}; return
			}
		}
	}()
	select {
	case r := <-ch:
		return r.data, r.err
	case <-time.After(timeout):
		// Force the goroutine to unblock by closing the fd.
		// Note: caller's defer f.Close() may run on a closed fd; that's
		// harmless (returns EBADF, ignored).
		_ = f.Close()
		r := <-ch
		if r.err != nil && !isClosedErr(r.err) { return r.data, r.err }
		return r.data, nil
	}
}

func isClosedErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "file already closed")
}

func prepareCmd(s string) string {
	s = strings.TrimSpace(s)
	if s == "" { return "" }
	if !strings.HasPrefix(strings.ToUpper(s), "AT") { s = "AT" + s }
	return s
}

func atIsComplete(b []byte) bool {
	s := string(b)
	for _, term := range []string{"\nOK\r", "\nOK\n", "\r\nOK\r\n", "\nERROR\r", "\r\nERROR\r\n", "\nERROR\n"} {
		if strings.Contains(s, term) { return true }
	}
	if strings.Contains(s, "+CME ERROR") || strings.Contains(s, "+CMS ERROR") { return true }
	return false
}

func atStripEcho(raw, cmd string) string {
	lines := strings.Split(raw, "\n")
	out := make([]string, 0, len(lines))
	for _, ln := range lines {
		t := strings.TrimRight(ln, "\r ")
		if t == "" { continue }
		if t == cmd { continue }
		if t == "OK" { continue }
		out = append(out, t)
	}
	return strings.Join(out, "\n")
}
