package main

import (
	"os"
	"sync"
)

func init() {
	// real implementation of the atomic 0600 writer
	_osWriteFile600Impl = func(path string, data []byte) error {
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, data, 0600); err != nil { return err }
		return os.Rename(tmp, path)
	}
}

// Expose Once field type from sync for admin.go reassignment
var _ sync.Once
