//go:build standin

package main

// Test builds only: speech recognition by another program over HTTP, so the
// rest can be tested where the real model cannot be downloaded.

import (
	"bytes"
	"encoding/binary"
	"io"
	"net/http"
	"os"
)

type remoteASR string

func (u remoteASR) Transcribe(x []float32) string {
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, x)
	r, err := http.Post(string(u), "application/octet-stream", &b)
	if err != nil {
		return ""
	}
	defer r.Body.Close()
	t, _ := io.ReadAll(r.Body)
	return string(t)
}

func init() {
	if u := os.Getenv("MH_ASR_URL"); u != "" {
		makeASR = func(int) (ASR, error) { return remoteASR(u), nil }
	}
}
