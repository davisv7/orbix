// Package goahead is an internal client of the stock goahead admin on
// localhost:80. It replays Verizon's bespoke password_encode login
// crypto and holds the session cookie in memory.
//
// This is a MIGRATION helper. Every endpoint it powers is tracked in
// STATUS.md as "goahead-backed". The flip to killing goahead happens
// only when that list is empty.
package goahead

import (
	"bytes"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Client is safe for concurrent use. It lazily logs in on first Call and
// re-logs in on 302-to-login responses.
type Client struct {
	base     string // e.g. "http://127.0.0.1"
	username string
	password string

	mu      sync.Mutex
	http    *http.Client
	priKey  string
	timeHex string
	tStart  int64
}

func New(base, username, password string) (*Client, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	return &Client{
		base: strings.TrimRight(base, "/"), username: username, password: password,
		http: &http.Client{Jar: jar, Timeout: 10 * time.Second},
	}, nil
}

// Call POSTs an action/goform endpoint with a JSON body and decodes JSON.
// Lazily authenticates; retries once on auth-expired.
func (c *Client) Call(path string, body any, out any) error {
	return c.call(path, body, out, true)
}

func (c *Client) call(path string, body any, out any, retry bool) error {
	c.mu.Lock()
	if c.priKey == "" {
		if err := c.loginLocked(); err != nil {
			c.mu.Unlock(); return err
		}
	}
	c.mu.Unlock()

	var reqBody []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil { return err }
		reqBody = b
	} else {
		reqBody = []byte("")
	}
	req, err := http.NewRequest("POST", c.base+path, bytes.NewReader(reqBody))
	if err != nil { return err }
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Referer", c.base+"/common/home.html")
	resp, err := c.http.Do(req)
	if err != nil { return err }
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	// If redirected to login, we may have lost the session.
	if resp.StatusCode == 302 && retry {
		c.mu.Lock(); c.priKey = ""; c.mu.Unlock()
		return c.call(path, body, out, false)
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("goahead %s: HTTP %d: %s", path, resp.StatusCode, b)
	}
	if out == nil { return nil }
	return json.Unmarshal(b, out)
}

// --- Login flow (replays /goform/GetLoginInfo + /goform/login) ---

type loginInfo struct {
	Retcode int    `json:"retcode"`
	PriKey  string `json:"priKey"`
}

func (c *Client) loginLocked() error {
	var info loginInfo
	if err := c.rawPostJSON("/goform/GetLoginInfo", nil, &info); err != nil {
		return err
	}
	parts := strings.SplitN(info.PriKey, "x", 2)
	if len(parts) != 2 {
		return fmt.Errorf("goahead: bad priKey %q", info.PriKey)
	}
	c.priKey, c.timeHex = parts[0], parts[1]
	c.tStart = time.Now().Unix()
	// PIN status read is a parity gesture the UI makes before login.
	_ = c.rawPostJSON("/goform/GetPinManageStatus", nil, &struct{}{})
	// Build login body.
	md5User := md5hex(c.username)
	md5Pass := md5hex(c.password)
	enc := passwordEncode(md5Pass, c.priKey, c.timeHex, c.tStart)
	body := map[string]any{"username": md5User, "password": enc}
	var res struct{ Retcode int `json:"retcode"` }
	if err := c.rawPostJSON("/goform/login", body, &res); err != nil {
		return err
	}
	if res.Retcode != 0 {
		return fmt.Errorf("goahead: login retcode %d", res.Retcode)
	}
	return nil
}

func (c *Client) rawPostJSON(path string, body any, out any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body); if err != nil { return err }
		r = bytes.NewReader(b)
	} else {
		r = bytes.NewReader([]byte{})
	}
	req, err := http.NewRequest("POST", c.base+path, r); if err != nil { return err }
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req); if err != nil { return err }
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if out == nil { return nil }
	if len(b) == 0 || b[0] == '<' {
		// HTML returned (redirect-to-home-stub); unauthenticated.
		return errors.New("goahead: not authenticated")
	}
	return json.Unmarshal(b, out)
}

// --- password_encode (ported from encryption.js in the stock admin) ---

func md5hex(s string) string {
	h := md5.Sum([]byte(s))
	return hex.EncodeToString(h[:])
}

// Pool selection in password_encode is based on character class of the
// plaintext. md5 output is lowercase hex only, so we always land on
// g_s_pass_lower_num (26 chars repeated to make 260). We hardcode that.
var glowerNum = func() []byte {
	row1 := "1234567890123" + "abcdefghijklm" // 13 digits + 13 letters = 26
	row2 := "4567890123456" + "nopqrstuvwxyz" // 13 digits + 13 letters = 26
	var out []byte
	for i := 0; i < 5; i++ {
		out = append(out, []byte(row1)...)
		out = append(out, []byte(row2)...)
	}
	return out // 260 bytes
}()

func passwordEncode(password, secret, tsHex string, tStart int64) string {
	num14 := rand.Intn(4) + 1
	num255 := make([]int, num14)
	splicePool := make([]byte, 0, num14)
	for i := num14 - 1; i >= 0; i-- {
		num255[i] = rand.Intn(256)
		splicePool = append(splicePool, glowerNum[num255[i]])
	}
	splicPsw := append(splicePool, []byte(password)...)
	k, _ := strconv.ParseUint(secret, 16, 64)
	for i := 0; i < 4; i++ {
		n := int((k>>(i*8))&0xff) % len(splicPsw)
		j := i % len(splicPsw)
		splicPsw[n], splicPsw[j] = splicPsw[j], splicPsw[n]
	}
	rndHex := ""
	for _, b := range num255 { rndHex += fmt.Sprintf("%02x", b) }
	end := time.Now().Unix()
	tsInt, _ := strconv.ParseUint(tsHex, 16, 64)
	tsNow := strconv.FormatUint(tsInt+uint64(end-tStart), 16)
	msg := rndHex + "x" + tsNow + ":" + string(splicPsw)
	b := []byte(base64.StdEncoding.EncodeToString([]byte(msg)))
	for i := 0; i < 4; i++ {
		n := int((k>>(i*8))&0xff) % len(b)
		j := i % len(b)
		b[n], b[j] = b[j], b[n]
	}
	return string(b)
}

// Ensure math/rand seeds non-deterministically.
func init() { rand.Seed(time.Now().UnixNano()) }
// url import kept for linter; used in future PUT/GET helpers.
var _ = url.Values{}
