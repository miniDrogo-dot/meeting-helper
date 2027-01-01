// MeetingHelper listens to a meeting on this computer, shows live captions,
// tells the user's voice from other people's, translates, and helps the user
// speak up. All processing is local.
package main

import (
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/gen2brain/malgo"
	sherpa "github.com/k2-fsa/sherpa-onnx-go/v2/sherpa_onnx"
)

const version = "0.2.0"

//go:embed web
var webFS embed.FS

var (
	exeDir  string
	logger  = log.New(io.Discard, "", log.LstdFlags)
	exitNow = make(chan struct{})
)

// The log holds timings and errors only, never what was said.
func logf(f string, v ...any) { logger.Printf(f, v...) }
func cpuCount() int           { return runtime.NumCPU() }

func readJSON(path string, v any) bool {
	b, err := os.ReadFile(path)
	return err == nil && json.Unmarshal(b, v) == nil
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ---- events to the window ----

type Hub struct {
	mu   sync.Mutex
	subs map[chan []byte]bool
	last time.Time // when the last window went away
}

func newHub() *Hub { return &Hub{subs: map[chan []byte]bool{}, last: time.Now()} }

func (h *Hub) Send(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.subs {
		select {
		case c <- b:
		default: // a stuck window must not hold up listening
		}
	}
}

func (h *Hub) idle() time.Duration {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.subs) > 0 {
		return 0
	}
	return time.Since(h.last)
}

func (a *App) toast(t string) { a.hub.Send(map[string]any{"type": "toast", "text": t}) }

func (a *App) state() map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	st := map[string]any{"type": "state", "version": version, "settings": a.set, "models": a.models.List(), "asr": a.asrState,
		"listening": a.listening, "mode": a.mode, "enrolling": a.enroll != nil, "ram": totalRAM() >> 20, "hasNotes": len(a.cards)}
	if a.voice != nil {
		st["voice"] = map[string]any{"seconds": a.voice.Seconds, "self": a.voice.Self, "made": a.voice.Made}
	}
	return st
}

func (a *App) pushState() { a.hub.Send(a.state()) }

func (a *App) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	c := make(chan []byte, 512)
	a.hub.mu.Lock()
	a.hub.subs[c] = true
	a.hub.mu.Unlock()
	defer func() {
		a.hub.mu.Lock()
		delete(a.hub.subs, c)
		a.hub.last = time.Now()
		a.hub.mu.Unlock()
	}()
	first, _ := json.Marshal(a.state())
	fmt.Fprintf(w, "data: %s\n\n", first)
	a.mu.Lock()
	all := []Line{}
	for _, id := range a.order {
		all = append(all, *a.lines[id])
	}
	an := a.analysis
	a.mu.Unlock()
	b, _ := json.Marshal(map[string]any{"type": "all", "lines": all, "analysis": an})
	fmt.Fprintf(w, "data: %s\n\n", b)
	fl.Flush()
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case b := <-c:
			if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
				return
			}
			fl.Flush()
		case <-tick.C:
			if _, err := io.WriteString(w, ": hi\n\n"); err != nil {
				return
			}
			fl.Flush()
		}
	}
}

type cmd struct {
	Cmd      string          `json:"cmd"`
	Text     string          `json:"text"`
	Key      string          `json:"key"`
	ID       int             `json:"id"`
	Keep     bool            `json:"keep"`
	Settings *Settings       `json:"settings"`
	Data     json.RawMessage `json:"data"`
	Question string          `json:"question"`
	Points   string          `json:"points"`
}

func (a *App) run(c cmd) (any, error) {
	switch c.Cmd {
	case "start":
		if c.Text != "room" {
			c.Text = "call"
		}
		return nil, a.Start(c.Text)
	case "stop":
		a.Stop()
	case "clear":
		a.Clear()
	case "devices":
		return map[string]any{"mic": listDevices(malgo.Capture), "out": listDevices(malgo.Playback)}, nil
	case "settings":
		if c.Settings == nil {
			return nil, fmt.Errorf("空的设置")
		}
		a.mu.Lock()
		was := a.set.Translate
		a.set = *c.Settings
		a.set.Threshold = max(0.3, min(0.75, a.set.Threshold))
		s, on := a.set, a.listening
		a.mu.Unlock()
		if s.Translate && !was && on && a.models.Has("mt") {
			go a.warm(a.mt)
		}
		a.pushState()
		return nil, writeJSON("settings.json", s)
	case "loadASR":
		a.loadASR()
	case "download":
		a.models.Download(c.Key)
	case "pause":
		a.models.Cancel(c.Key)
	case "deleteModel":
		switch c.Key {
		case "mt":
			a.mt.Stop()
		case "chat":
			a.chat.Stop()
		case "asr":
			if a.asr != nil {
				return nil, fmt.Errorf("语音识别正在用，删不了。要删的话，关掉程序后删数据文件夹里的 models")
			}
			a.asrState = "none"
		}
		return nil, a.models.Delete(c.Key)
	case "enrollStart":
		return nil, a.EnrollStart()
	case "enrollStop":
		return nil, a.EnrollStop(c.Keep)
	case "deleteVoice":
		a.DeleteVoice()
	case "relabel":
		a.Relabel(c.ID, c.Text)
	case "zh2en":
		if !a.models.Has("mt") {
			return nil, fmt.Errorf("要先下载“中英翻译”模型")
		}
		return a.toEnglish(c.Text)
	case "polish":
		return a.Polish(c.Text)
	case "questions":
		return a.Questions()
	case "analyse":
		return nil, a.Analyse()
	case "review":
		return a.Review(c.Question, c.Points, c.Text)
	case "cue":
		return a.Cue(c.Question, c.Points)
	case "notes":
		a.mu.Lock()
		t := a.notes
		a.mu.Unlock()
		if t == "" {
			b, _ := webFS.ReadFile("web/notes_template.md")
			t = string(b)
		}
		return t, nil
	case "saveNotes":
		if err := os.WriteFile(notesFile, []byte(c.Text), 0o600); err != nil {
			return nil, err
		}
		a.mu.Lock()
		a.notes, a.cards = c.Text, parseNotes(c.Text)
		n := len(a.cards)
		a.mu.Unlock()
		a.pushState()
		return n, nil
	case "lookup": // try the notes with a typed question
		a.mu.Lock()
		cs := a.cards
		a.mu.Unlock()
		return matchNotes(cs, c.Text), nil
	case "bank":
		b, err := os.ReadFile("bank.json")
		if err != nil {
			b, _ = webFS.ReadFile("web/bank_sample.json")
		}
		return json.RawMessage(b), nil
	case "saveBank":
		if len(c.Data) == 0 || string(c.Data) == "null" {
			os.Remove("bank.json")
			return nil, nil
		}
		return nil, os.WriteFile("bank.json", c.Data, 0o600)
	case "selftest":
		return a.selfTest(), nil
	case "openData":
		d, _ := os.Getwd()
		return nil, openDefault(d)
	case "quit":
		go func() { time.Sleep(300 * time.Millisecond); a.shutdown() }()
	default:
		return nil, fmt.Errorf("unknown command")
	}
	return nil, nil
}

var once sync.Once

func (a *App) shutdown() {
	once.Do(func() {
		a.Stop()
		a.mt.Stop()
		a.chat.Stop()
		os.Remove("running.json")
		close(exitNow)
	})
}

// handler lets in only this program's own window: requests must carry the
// random token and name 127.0.0.1, so web pages cannot reach it.
func (a *App) handler(token, host string) http.Handler {
	sub, _ := fs.Sub(webFS, "web")
	files := http.FileServer(http.FS(sub))
	mux := http.NewServeMux()
	mux.HandleFunc("/events", a.events)
	mux.HandleFunc("/cmd", func(w http.ResponseWriter, r *http.Request) {
		var c cmd
		if r.Method != "POST" || json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&c) != nil {
			http.Error(w, "bad request", 400)
			return
		}
		v, err := a.run(c)
		out := map[string]any{"ok": err == nil, "value": v}
		if err != nil {
			out["error"] = err.Error()
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("/show", func(w http.ResponseWriter, r *http.Request) { openWindow("http://" + host + "/?t=" + token) })
	mux.Handle("/", files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host {
			http.Error(w, "forbidden", 403)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; object-src 'none'; base-uri 'none'; form-action 'none'")
		w.Header().Set("Cache-Control", "no-store")
		if r.URL.Path == "/events" || r.URL.Path == "/cmd" || r.URL.Path == "/show" {
			if r.Header.Get("X-Token") != token && r.URL.Query().Get("t") != token {
				http.Error(w, "forbidden", 403)
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

func openWindow(url string) {
	if os.Getenv("MH_NO_WINDOW") != "" {
		return
	}
	for _, b := range browserCandidates() {
		if _, err := os.Stat(b); err != nil {
			continue
		}
		c := exec.Command(b, "--app="+url, "--window-size=1200,820")
		if c.Start() == nil {
			go c.Wait()
			return
		}
	}
	if err := openDefault(url); err != nil {
		messageBox("没找到浏览器。请把这个网址粘到 Edge 或 Chrome 里打开：\n" + url)
	}
}

// copyAssets puts the two small bundled models in the data folder, so that
// they can be opened by a plain relative path whatever the folder is called.
func copyAssets() error {
	if err := os.MkdirAll("assets", 0o755); err != nil {
		return err
	}
	for _, n := range []string{"silero_vad.onnx", "campplus.onnx", "selftest.wav"} {
		src := filepath.Join(exeDir, "assets", n)
		si, err := os.Stat(src)
		if err != nil {
			return fmt.Errorf("缺少文件 assets\\%s", n)
		}
		if di, err := os.Stat("assets/" + n); err == nil && di.Size() == si.Size() {
			continue
		}
		b, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		if err := os.WriteFile("assets/"+n, b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func fatal(err error) {
	logf("fatal: %v", err)
	messageBox("会议助手打不开：" + err.Error() + "\n\n请先把压缩包完整解压，再从解压后的文件夹里打开。")
	os.Exit(1)
}

func main() {
	port := flag.Int("port", 0, "")
	flag.Parse()
	exe, _ := os.Executable()
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	exeDir = filepath.Dir(exe)
	data := os.Getenv("MH_DATA")
	if data == "" {
		data = defaultDataDir()
	}
	if err := os.MkdirAll(data, 0o700); err != nil {
		fatal(err)
	}
	if err := os.Chdir(data); err != nil {
		fatal(err)
	}
	if fi, err := os.Stat("log.txt"); err == nil && fi.Size() > 1<<20 {
		os.Remove("log.txt")
	}
	if f, err := os.OpenFile("log.txt", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		logger.SetOutput(f)
	}
	logf("start %s, %d cpus, %d MB", version, cpuCount(), totalRAM()>>20)

	// already open? then just bring up its window again
	var run struct{ Host, Token string }
	if readJSON("running.json", &run) && run.Host != "" {
		c := http.Client{Timeout: 2 * time.Second}
		if r, err := c.Get("http://" + run.Host + "/show?t=" + run.Token); err == nil {
			r.Body.Close()
			if r.StatusCode == 200 {
				return
			}
		}
	}

	initSystem()
	if err := copyAssets(); err != nil {
		fatal(err)
	}
	if err := initAudio(); err != nil {
		logf("audio: %v", err)
	}
	a := newApp()
	spk, err := newSpeaker()
	if err != nil {
		fatal(err)
	}
	a.spk = spk

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		fatal(err)
	}
	host, token := ln.Addr().String(), randHex(16)
	writeJSON("running.json", map[string]string{"Host": host, "Token": token})
	go http.Serve(ln, a.handler(token, host))
	if a.models.Has("asr") {
		if _, err := os.Stat(loadingMark); err == nil {
			a.asrState = "crashed"
			logf("speech model did not finish loading last time")
		} else {
			a.loadASR()
		}
	}
	openWindow("http://" + host + "/?t=" + token)

	// closing the window stops the listening, then the program
	go func() {
		for range time.Tick(time.Second) {
			d := a.hub.idle()
			busy := false
			for _, m := range a.models.List() {
				busy = busy || m.Busy
			}
			a.mu.Lock()
			on := a.listening || a.enroll != nil
			a.mu.Unlock()
			if on && d > 8*time.Second {
				a.EnrollStop(false)
				a.Stop()
			}
			if d > 45*time.Second && !busy && os.Getenv("MH_NO_WINDOW") == "" {
				a.shutdown()
			}
		}
	}()
	<-exitNow
	logf("bye")
}

// ---- self test: a short bundled clip goes through every step ----

func readWav(p string) []float32 {
	w := sherpa.ReadWave(p)
	if w == nil {
		return nil
	}
	return w.Samples
}

func (a *App) selfTest() string {
	var b strings.Builder
	say := func(f string, v ...any) { fmt.Fprintf(&b, f+"\n", v...) }
	say("会议助手 %s 自检  %s", version, time.Now().Format("2006-01-02 15:04"))
	say("处理器线程 %d，内存 %.1f GB", cpuCount(), float64(totalRAM())/(1<<30))
	x := readWav("assets/selftest.wav")
	if len(x) == 0 {
		say("✗ 测试录音读不出来")
		return b.String()
	}
	secs := float64(len(x)) / rate
	v, err := newVAD()
	if err != nil {
		say("✗ 语音检测：%v", err)
		return b.String()
	}
	var got []Segment
	s := &Segmenter{vad: v, NewID: func() int { return 0 }, Emit: func(g Segment) {
		if g.Final {
			got = append(got, g)
		}
	}}
	s.Push(append(append([]float32{}, x...), make([]float32, rate)...))
	s.Flush()
	sherpa.DeleteVoiceActivityDetector(v)
	say("%s 语音检测：找到 %d 句（应该是 4 句）", mark(len(got) == 4), len(got))
	if len(got) == 4 {
		e := make([][]float32, 4)
		t := time.Now()
		for i, g := range got {
			e[i] = a.spk.Embed(g.Samples)
		}
		same, diff := min(cosine(e[0], e[2]), cosine(e[1], e[3])), max(cosine(e[0], e[1]), cosine(e[2], e[3]), cosine(e[0], e[3]))
		say("%s 认声音：同一个人 %.2f，不同人 %.2f，每句 %d 毫秒", mark(same > 0.6 && diff < 0.5), same, diff, time.Since(t).Milliseconds()/4)
	}
	a.mu.Lock()
	asr, st := a.asr, a.asrState
	a.mu.Unlock()
	if asr == nil {
		say("– 语音识别：%s", map[string]string{"none": "模型还没下载", "loading": "还在加载"}[st]+func() string {
			if st != "none" && st != "loading" {
				return st
			}
			return ""
		}())
	} else {
		t := time.Now()
		text := ""
		for _, g := range got {
			text += asr.Transcribe(g.Samples) + " "
		}
		d := time.Since(t).Seconds()
		say("%s 语音识别：%.1f 秒的录音用了 %.1f 秒", mark(sameWords(selfTestWords, text) > 0.7 && d < secs*0.6), secs, d)
		say("   听到：%s", text)
	}
	if !a.models.Has("mt") {
		say("– 翻译：模型还没下载")
	} else {
		t := time.Now()
		_, err := a.toChinese("Hello.")
		load := time.Since(t).Seconds()
		t = time.Now()
		zh, err2 := a.toChinese("Can you send me the updated drawings by Friday afternoon?")
		d := time.Since(t).Seconds()
		if err != nil || err2 != nil {
			say("✗ 翻译：%v %v", err, err2)
		} else {
			say("%s 翻译：启动 %.1f 秒，一句 %.1f 秒", mark(d < 5 && hasLetter(zh)), load, d)
			say("   %s", zh)
			t = time.Now()
			en, err := a.toEnglish("我觉得排水那部分还需要再核对一下，周五之前我可以给你结果。")
			if err != nil {
				say("✗ 中文变英文：%v", err)
			} else {
				say("%s 中文变英文：%.1f 秒", mark(len(words(en)) > 4), time.Since(t).Seconds())
				say("   %s", en)
			}
		}
	}
	if !a.models.Has("chat") {
		say("– 会议分析：模型还没下载")
	} else {
		t := time.Now()
		p, err := a.Polish("我想确认一下截止日期是不是周五")
		if err != nil {
			say("✗ 会议分析：%v", err)
		} else {
			say("%s 会议分析模型：第一次回答用了 %.1f 秒（包括启动）", mark(len(p) == 2), time.Since(t).Seconds())
			for _, i := range p {
				say("   %s（%s）", i.En, i.Zh)
			}
		}
	}
	mics, outs := listDevices(malgo.Capture), listDevices(malgo.Playback)
	say("%s 麦克风 %d 个，扬声器或耳机 %d 个", mark(len(mics) > 0 && len(outs) > 0), len(mics), len(outs))
	for _, src := range []string{"mic", "pc"} {
		name := map[string]string{"mic": "麦克风", "pc": "电脑声音"}[src]
		var mu sync.Mutex
		pk := 0.0
		dev := a.set.Mic
		if src == "pc" {
			dev = a.set.Out
		}
		c, err := openCapture(src, dev, func(x []float32) { mu.Lock(); pk = max(pk, rms(x)); mu.Unlock() })
		if err != nil {
			say("✗ %s：打不开（%v）", name, err)
			continue
		}
		time.Sleep(1500 * time.Millisecond)
		c.Close()
		say("✓ %s：能打开，刚才的音量 %.4f", name, pk)
	}
	say("这份报告不含你说过的话，可以放心发给 Claude。")
	return b.String()
}

const selfTestWords = "good morning everyone the survey data came in last week thanks can you send the drawings by friday yes i will send them on thursday afternoon great let us move on to the drainage design"

func mark(ok bool) string {
	if ok {
		return "✓"
	}
	return "✗"
}
