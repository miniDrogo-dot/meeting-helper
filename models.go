package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type modelFile struct {
	path, url, sha string
	about          int64 // rough size, shown before the download starts
}

type modelSet struct {
	Key, Title, Note, License string
	files                     []modelFile
}

const (
	parakeetURL = "https://huggingface.co/csukuangfj/sherpa-onnx-nemo-parakeet-tdt-0.6b-v2-int8/resolve/84b478d541cdbf0c296a7ab5f1e20a6f8f998114/"
	mtFile      = "models/mt/Hy-MT2-1.8B-Q4_K_M.gguf"
	chatFile    = "models/chat/Qwen3.5-4B-Q4_K_M.gguf"
)

// The addresses are pinned to one revision and the files are checked against
// the SHA-256 that the model page lists.
var modelSets = []modelSet{
	{"asr", "语音识别", "把英文说话变成文字，必须下载", "CC-BY-4.0 (NVIDIA Parakeet TDT 0.6B v2)", []modelFile{
		{asrDir + "tokens.txt", parakeetURL + "tokens.txt", "", 9_380},
		{asrDir + "joiner.int8.onnx", parakeetURL + "joiner.int8.onnx", "77a29f3e5ac7d37074e0af465391b80f314015d5b97f0f90c6c7767f1d56f428", 1_740_000},
		{asrDir + "decoder.int8.onnx", parakeetURL + "decoder.int8.onnx", "4d097bae3bac5c96018d5293ba39f1b657296102b142affda40378f38b020f41", 7_260_000},
		{asrDir + "encoder.int8.onnx", parakeetURL + "encoder.int8.onnx", "92a10bd9c23936ea0566c29f963bc57c2a5df4261b6a8921c39abea66557ca8b", 652_000_000},
	}},
	{"mt", "中英翻译", "对方的话变中文、你的中文想法变英文", "Apache-2.0 (Tencent Hy-MT2 1.8B)", []modelFile{
		{mtFile, "https://huggingface.co/tencent/Hy-MT2-1.8B-GGUF/resolve/b27182d810fa3ceb6ed04e7c324c54e35c0d209c/Hy-MT2-1.8B-Q4_K_M.gguf", "dc5f44fcf1fa496ee7ad725982c0c8c553a4de00259b53af84c4b89fb0c06699", 1_130_000_000},
	}},
	{"chat", "会议分析", "总结要点、建议可以问的问题、点评排练，可以以后再下载", "Apache-2.0 (Qwen3.5 4B)", []modelFile{
		{chatFile, "https://huggingface.co/unsloth/Qwen3.5-4B-GGUF/resolve/720bb031aae5488eae5d6a78768e6d826662b2ae/Qwen3.5-4B-Q4_K_M.gguf", "00fe7986ff5f6b463e62455821146049db6f9313603938a70800d1fb69ef11a4", 2_740_000_000},
	}},
}

type ModelStatus struct {
	Key     string `json:"key"`
	Title   string `json:"title"`
	Note    string `json:"note"`
	License string `json:"license"`
	Ready   bool   `json:"ready"`
	Busy    bool   `json:"busy"`
	Done    int64  `json:"done"`
	Total   int64  `json:"total"`
	Error   string `json:"error"`
}

type Models struct {
	mu     sync.Mutex
	st     map[string]*ModelStatus
	cancel map[string]context.CancelFunc
	notify func()
	ready  func(key string)
}

func newModels(notify func(), ready func(string)) *Models {
	m := &Models{st: map[string]*ModelStatus{}, cancel: map[string]context.CancelFunc{}, notify: notify, ready: ready}
	for _, s := range modelSets {
		st := &ModelStatus{Key: s.Key, Title: s.Title, Note: s.Note, License: s.License, Ready: true}
		for _, f := range s.files {
			st.Total += f.about
			if _, err := os.Stat(f.path); err != nil { // a file gets its real name only after the check
				st.Ready = false
			}
		}
		m.st[s.Key] = st
	}
	return m
}

func (m *Models) Has(key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.st[key].Ready
}

func (m *Models) List() []ModelStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []ModelStatus{}
	for _, s := range modelSets {
		out = append(out, *m.st[s.Key])
	}
	return out
}

func (m *Models) Cancel(key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if c := m.cancel[key]; c != nil {
		c()
	}
}

func (m *Models) Download(key string) {
	m.mu.Lock()
	st := m.st[key]
	if st == nil || st.Busy || st.Ready {
		m.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel[key] = cancel
	st.Busy, st.Error, st.Done = true, "", 0
	m.mu.Unlock()
	m.notify()
	go func() {
		defer cancel()
		var err error
		for _, s := range modelSets {
			if s.Key != key {
				continue
			}
			for _, f := range s.files {
				if err = m.fetch(ctx, st, f); err != nil {
					break
				}
			}
		}
		m.mu.Lock()
		st.Busy = false
		if errors.Is(err, context.Canceled) {
			st.Error = "已暂停，再点一次会接着下载"
		} else if err != nil {
			st.Error = err.Error()
		} else {
			st.Ready = true
		}
		ok := st.Ready
		m.mu.Unlock()
		if err != nil {
			logf("download %s: %v", key, err)
		}
		m.notify()
		if ok {
			m.ready(key)
		}
	}()
}

func (m *Models) add(st *ModelStatus, n int64) {
	m.mu.Lock()
	st.Done += n
	m.mu.Unlock()
}

func (m *Models) fetch(ctx context.Context, st *ModelStatus, f modelFile) error {
	if fi, err := os.Stat(f.path); err == nil {
		m.add(st, fi.Size())
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(f.path), 0o755); err != nil {
		return err
	}
	part := f.path + ".part"
	h := sha256.New()
	var last error
	for try := 0; try < 8; try++ {
		if try > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(min(try, 5)) * 2 * time.Second):
			}
		}
		// pick up where the last attempt stopped
		h.Reset()
		var have int64
		if p, err := os.Open(part); err == nil {
			have, _ = io.Copy(h, p)
			p.Close()
		}
		m.add(st, have)
		n, done, err := m.stream(ctx, st, f, part, have, h)
		if ctx.Err() != nil {
			return context.Canceled
		}
		if done {
			got := hex.EncodeToString(h.Sum(nil))
			if f.sha != "" && got != f.sha {
				m.add(st, -(have + n))
				os.Remove(part)
				last = errors.New("下载的文件和官方的不一致，已经删掉，请再点一次下载")
				logf("sha mismatch %s got %s", f.path, got)
				continue
			}
			return os.Rename(part, f.path)
		}
		m.add(st, -(have + n))
		last = err
		logf("download retry %d: %v", try, err)
	}
	return fmt.Errorf("下载没有完成，请检查网络后再点一次，会接着下载（%v）", last)
}

var httpDL = &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: 40 * time.Second, TLSHandshakeTimeout: 20 * time.Second}}

func (m *Models) stream(ctx context.Context, st *ModelStatus, f modelFile, part string, have int64, h io.Writer) (int64, bool, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	req, _ := http.NewRequestWithContext(ctx, "GET", f.url, nil)
	req.Header.Set("User-Agent", "MeetingHelper")
	if have > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	res, err := httpDL.Do(req)
	if err != nil {
		return 0, false, err
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == 416 && have > 0: // already have all of it
		return 0, true, nil
	case have > 0 && res.StatusCode != 206:
		os.Remove(part)
		return 0, false, fmt.Errorf("HTTP %d", res.StatusCode)
	case res.StatusCode != 200 && res.StatusCode != 206:
		return 0, false, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	out, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return 0, false, err
	}
	defer out.Close()
	stall := time.AfterFunc(60*time.Second, stop)
	defer stall.Stop()
	buf := make([]byte, 1<<18)
	var n int64
	lastSay := time.Now()
	for {
		k, err := res.Body.Read(buf)
		if k > 0 {
			stall.Reset(60 * time.Second)
			if _, e := out.Write(buf[:k]); e != nil {
				return n, false, fmt.Errorf("写不进硬盘，可能空间不够：%w", e)
			}
			h.Write(buf[:k])
			n += int64(k)
			m.add(st, int64(k))
			if time.Since(lastSay) > 500*time.Millisecond {
				lastSay = time.Now()
				m.notify()
			}
		}
		if err == io.EOF {
			if res.ContentLength > 0 && n != res.ContentLength {
				return n, false, io.ErrUnexpectedEOF
			}
			return n, true, nil
		}
		if err != nil {
			return n, false, err
		}
	}
}

func (m *Models) Delete(key string) error {
	m.Cancel(key)
	for _, s := range modelSets {
		if s.Key == key {
			for _, f := range s.files {
				os.Remove(f.path + ".part")
				if err := os.Remove(f.path); err != nil && !os.IsNotExist(err) {
					return err
				}
			}
			m.mu.Lock()
			m.st[key].Ready, m.st[key].Done = false, 0
			m.mu.Unlock()
		}
	}
	m.notify()
	return nil
}
