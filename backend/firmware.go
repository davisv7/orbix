// Firmware upgrade: host-images-locally.
//
// Flow (mirrors the stock FOTA):
//   1. POST /api/v1/firmware/upload   -- raw ZIP body, staged to /data/hacks/var/firmware-staged.zip
//   2. GET  /api/v1/firmware          -- status + staged metadata + device version
//   3. POST /api/v1/firmware/flash    -- copies staged -> /cache/update.zip,
//                                        writes /cache/recovery/command,
//                                        reboots. Recovery takes it from there.
//   4. DELETE /api/v1/firmware        -- clear staged blob
//
// Guards on /flash:
//   - confirm="FLASH" exact match in body
//   - staged file must exist and start with "PK\003\004" (ZIP magic)
//   - minimum 1MB size sanity check
//
// Never live-test on a device you can't unbrick via EDL.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"time"
)

const (
	stagedFirmware       = "/data/hacks/var/firmware-staged.zip"
	cacheUpdatePath      = "/cache/update.zip"
	recoveryCommandDir   = "/cache/recovery"
	recoveryCommandFile  = "/cache/recovery/command"
)

// Max upload size: 128 MB. The RC400L's firmware images are tens of MB.
const maxFirmwareBytes = 128 << 20

func firmwareUploadHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	if err := os.MkdirAll("/data/hacks/var", 0755); err != nil {
		writeErr(w, 500, err.Error()); return
	}
	tmp := stagedFirmware + ".tmp"
	f, err := os.Create(tmp)
	if err != nil { writeErr(w, 500, err.Error()); return }
	n, err := io.Copy(f, http.MaxBytesReader(w, r.Body, maxFirmwareBytes))
	closeErr := f.Close()
	if err != nil {
		os.Remove(tmp); writeErr(w, 400, err.Error()); return
	}
	if closeErr != nil {
		os.Remove(tmp); writeErr(w, 500, closeErr.Error()); return
	}
	if err := os.Rename(tmp, stagedFirmware); err != nil {
		writeErr(w, 500, err.Error()); return
	}
	writeJSON(w, 200, map[string]any{"uploaded": true, "bytes": n, "path": stagedFirmware})
}

type stagedInfo struct {
	Path   string `json:"path"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
	Valid  bool   `json:"valid"`  // looks like a ZIP
}

func inspectStaged() *stagedInfo {
	st, err := os.Stat(stagedFirmware)
	if err != nil { return nil }
	info := &stagedInfo{Path: stagedFirmware, Bytes: st.Size()}
	f, err := os.Open(stagedFirmware)
	if err != nil { return info }
	defer f.Close()
	hdr := make([]byte, 4)
	if _, err := io.ReadFull(f, hdr); err == nil {
		info.Valid = hdr[0] == 'P' && hdr[1] == 'K' && hdr[2] == 3 && hdr[3] == 4
	}
	// Streamed hash.
	if _, err := f.Seek(0, 0); err == nil {
		h := sha256.New()
		if _, err := io.Copy(h, f); err == nil {
			info.SHA256 = hex.EncodeToString(h.Sum(nil))
		}
	}
	return info
}

func firmwareStatusHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case "GET":
		writeJSON(w, 200, map[string]any{
			"source":          "native-file",
			"deviceFirmware":  "ORB400L_V1.2.0_BVZRT",
			"staged":          inspectStaged(),
			"flashInstructions": "POST /api/v1/firmware/flash with body {\"confirm\":\"FLASH\"} after upload",
		})
	case "DELETE":
		err := os.Remove(stagedFirmware)
		if err != nil && !os.IsNotExist(err) { writeErr(w, 500, err.Error()); return }
		writeJSON(w, 200, map[string]any{"deleted": true})
	default:
		writeErr(w, 405, "method not allowed")
	}
}

func firmwareFlashHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" { writeErr(w, 405, "POST only"); return }
	var in struct{ Confirm string `json:"confirm"` }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, 400, err.Error()); return
	}
	if in.Confirm != "FLASH" { writeErr(w, 400, `missing confirm="FLASH"`); return }

	info := inspectStaged()
	if info == nil { writeErr(w, 400, "no staged firmware"); return }
	if !info.Valid { writeErr(w, 400, "staged file is not a ZIP"); return }
	if info.Bytes < 1<<20 { writeErr(w, 400, fmt.Sprintf("staged file suspiciously small (%d bytes); refusing", info.Bytes)); return }

	// Copy staged -> /cache/update.zip
	src, err := os.Open(stagedFirmware)
	if err != nil { writeErr(w, 500, err.Error()); return }
	defer src.Close()
	dst, err := os.Create(cacheUpdatePath)
	if err != nil { writeErr(w, 500, err.Error()); return }
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close(); os.Remove(cacheUpdatePath); writeErr(w, 500, err.Error()); return
	}
	if err := dst.Close(); err != nil { writeErr(w, 500, err.Error()); return }

	// Recovery expects a command file at /cache/recovery/command.
	// The stock /usr/bin/upgrade uses the same path; see its strings.
	if err := os.MkdirAll(recoveryCommandDir, 0755); err != nil {
		writeErr(w, 500, err.Error()); return
	}
	if err := os.WriteFile(recoveryCommandFile, []byte("--update_package="+cacheUpdatePath+"\n"), 0644); err != nil {
		writeErr(w, 500, err.Error()); return
	}

	// Reboot into recovery. Fire in the background so we can 202 first.
	go func() {
		time.Sleep(300 * time.Millisecond)
		_ = exec.Command("/sbin/reboot").Run()
	}()
	writeJSON(w, 202, map[string]any{
		"status":  "flashing",
		"via":     "recovery-command + reboot",
		"update":  cacheUpdatePath,
		"sha256":  info.SHA256,
		"bytes":   info.Bytes,
	})
}

func init() {
	Register("/api/v1/firmware",         firmwareStatusHandler)
	Register("/api/v1/firmware/upload",  firmwareUploadHandler)
	Register("/api/v1/firmware/flash",   firmwareFlashHandler)
}
