package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// LLM is one local language model, run by the bundled llama-server on
// 127.0.0.1 with a random key. Nothing is sent off this computer.
type LLM struct {
	name    string
	file    string
	ctxSize int
	threads int
	low     bool // run at low priority so captions stay smooth
	mu      sync.Mutex
	cmd     *exec.Cmd
	exited  chan struct{}
	port    int
	key     string
}

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func freePort() int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func (l *LLM) running() bool {
	if l.cmd == nil {
		return false
	}
	select {
	case <-l.exited:
		return false
	default:
		return true
	}
}

// Ensure starts the model if needed and waits until it can answer.
func (l *LLM) Ensure(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.running() {
		return nil
	}
	bin := filepath.Join(exeDir, "llama", "llama-server"+exeSuffix)
	if _, err := os.Stat(bin); err != nil {
		return errors.New("找不到 llama 文件夹，请重新解压整个压缩包")
	}
	l.port, l.key = freePort(), randHex(16)
	args := []string{"-m", l.file, "-c", strconv.Itoa(l.ctxSize), "-np", "1", "-t", strconv.Itoa(l.threads),
		"-ngl", "0", "--host", "127.0.0.1", "--port", strconv.Itoa(l.port), "--jinja", "--reasoning-budget", "0", "--no-ui", "--offline"}
	cmd := exec.Command(bin, args...)
	cmd.Env = append(os.Environ(), "LLAMA_API_KEY="+l.key)
	tail := &tailWriter{}
	cmd.Stdout, cmd.Stderr = nil, tail
	prepareChild(cmd, l.low)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("模型启动不了：%w", err)
	}
	adoptChild(cmd)
	exited := make(chan struct{})
	l.cmd, l.exited = cmd, exited
	go func() { cmd.Wait(); close(exited) }()
	t0 := time.Now()
	for time.Since(t0) < 180*time.Second {
		select {
		case <-exited:
			logf("%s exited while loading: %s", l.name, tail.String())
			return errors.New("模型没能启动，内存可能不够，或者文件损坏")
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
		r, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/health", l.port))
		if err == nil {
			r.Body.Close()
			if r.StatusCode == 200 {
				logf("%s ready in %.1fs", l.name, time.Since(t0).Seconds())
				return nil
			}
		}
	}
	return errors.New("模型启动太慢，请关掉一些程序再试")
}

func (l *LLM) Stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.running() {
		l.cmd.Process.Kill()
		<-l.exited
	}
	l.cmd = nil
}

type chatOpt struct {
	maxTokens int
	temp      float64
	schema    any
}

// Ask sends one question. cached prompts make repeated openings cheap.
func (l *LLM) Ask(ctx context.Context, system, user string, o chatOpt) (string, error) {
	if err := l.Ensure(ctx); err != nil {
		return "", err
	}
	msgs := []map[string]string{}
	if system != "" {
		msgs = append(msgs, map[string]string{"role": "system", "content": system})
	}
	msgs = append(msgs, map[string]string{"role": "user", "content": user})
	body := map[string]any{"messages": msgs, "max_tokens": o.maxTokens, "temperature": o.temp, "top_p": 0.8, "top_k": 20,
		"cache_prompt": true, "chat_template_kwargs": map[string]any{"enable_thinking": false}}
	if o.schema != nil {
		body["response_format"] = map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": "out", "strict": true, "schema": o.schema}}
	}
	b, _ := json.Marshal(body)
	l.mu.Lock()
	url, key := fmt.Sprintf("http://127.0.0.1:%d/v1/chat/completions", l.port), l.key
	l.mu.Unlock()
	req, _ := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return "", err
	}
	if res.StatusCode != 200 {
		logf("%s HTTP %d", l.name, res.StatusCode)
		return "", fmt.Errorf("模型没有回答（%d）", res.StatusCode)
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Choices) == 0 {
		return "", errors.New("模型的回答读不懂")
	}
	t := out.Choices[0].Message.Content
	if i := strings.LastIndex(t, "</think>"); i >= 0 {
		t = t[i+8:]
	}
	return strings.TrimSpace(t), nil
}

type tailWriter struct {
	mu sync.Mutex
	b  []byte
}

func (t *tailWriter) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if len(t.b) > 3000 {
		t.b = append([]byte(nil), t.b[len(t.b)-3000:]...)
	}
	return len(p), nil
}

func (t *tailWriter) String() string { t.mu.Lock(); defer t.mu.Unlock(); return string(t.b) }
