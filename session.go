package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	sherpa "github.com/k2-fsa/sherpa-onnx-go/v2/sherpa_onnx"
)

type Line struct {
	ID    int     `json:"id"`
	At    int64   `json:"at"`  // unix ms, for order and the clock shown
	Who   string  `json:"who"` // me, other
	Sure  bool    `json:"sure"`
	Score float64 `json:"score"`
	Src   string  `json:"src"` // mic, pc
	Text  string  `json:"text"`
	Zh    string  `json:"zh"`
	Final bool    `json:"final"`
	Q     int     `json:"q"`
	Cards []Card  `json:"cards,omitempty"`
}

type Settings struct {
	Mode      string   `json:"mode"` // call, room
	Mic       string   `json:"mic"`
	Out       string   `json:"out"`
	Names     []string `json:"names"`
	Threshold float64  `json:"threshold"`
	Translate bool     `json:"translate"`
	Auto      bool     `json:"auto"`
	Font      int      `json:"font"`
}

type App struct {
	mu       sync.Mutex
	set      Settings
	models   *Models
	spk      *Speaker
	asr      ASR
	asrState string // none, loading, ready, or an error
	voice    *VoiceProfile
	notes    string
	cards    []Card
	hub      *Hub
	mt, chat *LLM

	lines  map[int]*Line
	order  []int
	nextID atomic.Int64

	listening bool
	mode      string
	started   time.Time
	caps      []*Capture
	segs      map[string]*Segmenter
	segMu     map[string]*sync.Mutex
	pcVoice   []bool
	finals    chan job
	partial   chan job
	pending   atomic.Int64
	trans     chan int
	level     map[string]float64
	lastTalk  map[string]time.Time

	enroll   *enrolling
	analysis *Analysis
	upto     int // lines already in the analysis
	busyAI   atomic.Bool
}

type job struct {
	src  string
	seg  Segment
	t0   time.Time
	mode string
}

func newApp() *App {
	a := &App{lines: map[int]*Line{}, hub: newHub(), segs: map[string]*Segmenter{}, segMu: map[string]*sync.Mutex{},
		finals: make(chan job, 256), partial: make(chan job, 1), trans: make(chan int, 512),
		level: map[string]float64{}, lastTalk: map[string]time.Time{}, asrState: "none"}
	a.set = Settings{Mode: "call", Threshold: 0.5, Translate: true, Font: 18}
	readJSON("settings.json", &a.set)
	a.voice = loadProfile()
	if b, err := os.ReadFile(notesFile); err == nil {
		a.notes = string(b)
	}
	a.cards = parseNotes(a.notes)
	a.models = newModels(a.pushState, a.modelReady)
	n := cpuCount()
	a.mt = &LLM{name: "translate", file: mtFile, ctxSize: 2048, threads: clamp(n/2, 2, 6)}
	a.chat = &LLM{name: "analysis", file: chatFile, ctxSize: 8192, threads: clamp(n/2, 2, 6), low: true}
	for i := 0; i < 1; i++ {
		go a.recognise()
	}
	go a.translateLoop()
	go a.autoLoop()
	return a
}

const notesFile = "我的资料.md"

func clamp(v, lo, hi int) int { return max(lo, min(hi, v)) }

func (a *App) modelReady(key string) {
	switch key {
	case "asr":
		a.loadASR()
	case "mt":
		if a.set.Translate {
			go a.warm(a.mt)
		}
	}
}

func (a *App) warm(l *LLM) {
	if err := l.Ensure(context.Background()); err != nil {
		a.toast("翻译没有启动：" + err.Error())
	}
}

func (a *App) loadASR() {
	a.mu.Lock()
	if a.asrState == "loading" || a.asrState == "ready" {
		a.mu.Unlock()
		return
	}
	a.asrState = "loading"
	a.mu.Unlock()
	a.pushState()
	go func() {
		t0 := time.Now()
		// A damaged model ends the whole program, so leave a note while loading.
		// If the note is still there at the next start, loading waits for a click.
		os.WriteFile(loadingMark, nil, 0o600)
		defer os.Remove(loadingMark)
		r, err := makeASR(clamp(cpuCount()/2, 2, 4))
		if err == nil {
			r.Transcribe(make([]float32, rate)) // first run is slow, get it over with
		}
		a.mu.Lock()
		if err != nil {
			a.asrState = err.Error()
		} else {
			a.asr, a.asrState = r, "ready"
			logf("speech model ready in %.1fs", time.Since(t0).Seconds())
		}
		a.mu.Unlock()
		a.pushState()
	}()
}

const loadingMark = "asr_loading"

var makeASR = newASR

// ---- listening ----

func (a *App) Start(mode string) error {
	a.Stop()
	a.mu.Lock()
	if a.asrState != "ready" {
		a.mu.Unlock()
		return fmt.Errorf("语音识别还没准备好")
	}
	if a.enroll != nil {
		a.mu.Unlock()
		return fmt.Errorf("正在录你的声音，录完再开始")
	}
	set := a.set
	a.mode, a.started, a.pcVoice = mode, time.Now(), nil
	a.level, a.lastTalk = map[string]float64{}, map[string]time.Time{}
	a.mu.Unlock()
	srcs := []string{"mic"}
	if mode == "call" {
		srcs = append(srcs, "pc")
	}
	var caps []*Capture
	for _, src := range srcs {
		if err := a.addSource(src, mode); err != nil {
			return err
		}
		dev := set.Mic
		if src == "pc" {
			dev = set.Out
		}
		src := src
		c, err := openCapture(src, dev, func(x []float32) { a.feed(src, x) })
		if err != nil {
			for _, o := range caps {
				o.Close()
			}
			logf("open %s: %v", src, err)
			if src == "mic" {
				return fmt.Errorf("打不开麦克风。请看 Windows 设置 > 隐私和安全性 > 麦克风，把“允许桌面应用访问麦克风”打开（%v）", err)
			}
			return fmt.Errorf("听不到电脑声音：%v", err)
		}
		caps = append(caps, c)
	}
	a.mu.Lock()
	a.caps, a.listening = caps, true
	a.mu.Unlock()
	if set.Translate && a.models.Has("mt") {
		go a.warm(a.mt)
	}
	a.pushState()
	go a.meter()
	return nil
}

func (a *App) addSource(src, mode string) error {
	v, err := newVAD()
	if err != nil {
		return err
	}
	t0 := a.started
	s := &Segmenter{vad: v, NewID: func() int { return int(a.nextID.Add(1)) }}
	s.Emit = func(g Segment) {
		j := job{src: src, seg: g, t0: t0, mode: mode}
		if g.Final {
			a.pending.Add(1)
			a.finals <- j
			return
		}
		if a.pending.Load() == 0 {
			select {
			case a.partial <- j:
			default: // the recogniser is busy; the next partial will do
			}
		}
	}
	s.Voice = func(pos int64, sp bool) {
		a.mu.Lock()
		if src == "pc" {
			i := int(pos / win)
			for len(a.pcVoice) <= i {
				a.pcVoice = append(a.pcVoice, false)
			}
			a.pcVoice[i] = sp
		}
		if sp {
			a.lastTalk[src] = time.Now()
		}
		a.mu.Unlock()
	}
	a.mu.Lock()
	if old := a.segs[src]; old != nil {
		sherpa.DeleteVoiceActivityDetector(old.vad)
	}
	a.segs[src] = s
	if a.segMu[src] == nil {
		a.segMu[src] = &sync.Mutex{}
	}
	a.mu.Unlock()
	return nil
}

func (a *App) feed(src string, x []float32) {
	a.mu.Lock()
	s, m := a.segs[src], a.segMu[src]
	a.level[src] = max(a.level[src]*0.6, rms(x))
	a.mu.Unlock()
	if s == nil {
		return
	}
	m.Lock()
	s.Push(x)
	m.Unlock()
}

func (a *App) Stop() {
	a.mu.Lock()
	caps := a.caps
	a.caps = nil
	was := a.listening
	a.listening = false
	a.mu.Unlock()
	for _, c := range caps {
		c.Close()
	}
	if was {
		for _, src := range []string{"mic", "pc"} {
			a.mu.Lock()
			s, m := a.segs[src], a.segMu[src]
			a.mu.Unlock()
			if s != nil {
				m.Lock()
				s.Flush()
				m.Unlock()
			}
		}
		a.pushState()
	}
}

func (a *App) meter() {
	for {
		time.Sleep(150 * time.Millisecond)
		a.mu.Lock()
		if !a.listening {
			a.mu.Unlock()
			return
		}
		now := time.Now()
		quiet := now.Sub(a.started)
		for _, t := range a.lastTalk {
			quiet = min(quiet, now.Sub(t))
		}
		talk := map[string]bool{}
		for k, t := range a.lastTalk {
			talk[k] = now.Sub(t) < 250*time.Millisecond
		}
		ev := map[string]any{"type": "level", "mic": a.level["mic"], "pc": a.level["pc"], "micTalk": talk["mic"], "pcTalk": talk["pc"], "quiet": quiet.Milliseconds(), "heard": len(a.lastTalk) > 0}
		a.mu.Unlock()
		a.hub.Send(ev)
	}
}

// overlap: how much of this stretch the computer was also talking.
func (a *App) overlap(g Segment) float64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	from, n, k := int(g.Start/win), len(g.Samples)/win, 0
	if n == 0 {
		return 0
	}
	at := func(i int) bool { return i >= 0 && i < len(a.pcVoice) && a.pcVoice[i] }
	for i := from; i < from+n; i++ {
		if at(i) || at(i-6) || at(i+6) { // allow 0.2 s for the two devices' delay
			k++
		}
	}
	return float64(k) / float64(n)
}

func (a *App) recognise() {
	for {
		select {
		case j := <-a.finals:
			a.do(j)
			a.pending.Add(-1)
			continue
		default:
		}
		select {
		case j := <-a.finals:
			a.do(j)
			a.pending.Add(-1)
		case j := <-a.partial:
			a.do(j)
		}
	}
}

func (a *App) do(j job) {
	if j.src == "test" {
		return
	}
	a.mu.Lock()
	voice, thr, asr := a.voice, a.set.Threshold, a.asr
	a.mu.Unlock()
	if asr == nil {
		return
	}
	pieces := []Segment{j.seg}
	if j.seg.Final && j.mode == "room" && voice != nil {
		pieces = nil
		from := 0
		cuts := append(a.spk.splitTurns(j.seg.Samples, voice.Vector, thr), len(j.seg.Samples))
		for i, c := range cuts {
			g := Segment{ID: j.seg.ID, Start: j.seg.Start + int64(from), Samples: j.seg.Samples[from:c], Final: true}
			if i > 0 {
				g.ID = int(a.nextID.Add(1))
			}
			pieces = append(pieces, g)
			from = c
		}
	}
	for _, g := range pieces {
		text := asr.Transcribe(g.Samples)
		if len(words(text)) == 0 && !hasLetter(text) {
			if g.Final {
				a.drop(g.ID)
			}
			continue
		}
		l := Line{ID: g.ID, At: j.t0.UnixMilli() + g.Start*1000/rate, Src: j.src, Text: text, Final: g.Final}
		if !a.decide(&l, g, j, voice, thr) {
			a.drop(g.ID)
			continue
		}
		a.put(l)
	}
}

func hasLetter(s string) bool {
	for _, r := range s {
		if r > 127 {
			return true
		}
	}
	return false
}

// decide says who was talking. It returns false for the microphone hearing
// the loudspeakers, which would otherwise show every sentence twice.
func (a *App) decide(l *Line, g Segment, j job, voice *VoiceProfile, thr float64) bool {
	if j.src == "pc" {
		l.Who, l.Sure = "other", true
		return true
	}
	secs := float64(len(g.Samples)) / rate
	if voice != nil && secs > 0.5 {
		l.Score = cosine(a.spk.Embed(g.Samples), voice.Vector)
	}
	if j.mode == "call" {
		over := a.overlap(g)
		if over > 0.3 {
			if voice != nil && secs > 1 && l.Score < thr-0.12 {
				return false
			}
			if len(words(l.Text)) >= 3 && a.repeats(l) {
				return false
			}
		}
		l.Who, l.Sure = "me", true
		if voice != nil && secs > 1.2 && l.Score < thr-0.12 { // someone else in his room
			l.Who = "other"
		}
		return true
	}
	if voice == nil {
		l.Who, l.Sure = "other", false
		return true
	}
	line := thr
	if secs < 1.5 { // short sounds score lower
		line -= 0.08
	}
	l.Who = "other"
	if l.Score >= line {
		l.Who = "me"
	}
	d := l.Score - line
	l.Sure = secs >= 0.9 && (d > 0.06 || d < -0.06)
	return true
}

func (a *App) repeats(l *Line) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	near := ""
	for i := len(a.order) - 1; i >= 0 && i > len(a.order)-12; i-- {
		o := a.lines[a.order[i]]
		if o.Src == "pc" && l.At-o.At < 25_000 && o.At-l.At < 5_000 {
			near = o.Text + " " + near
		}
	}
	return sameWords(l.Text, near) >= 0.65
}

func (a *App) drop(id int) {
	a.mu.Lock()
	_, ok := a.lines[id]
	if ok {
		delete(a.lines, id)
		for i, o := range a.order {
			if o == id {
				a.order = append(a.order[:i], a.order[i+1:]...)
				break
			}
		}
	}
	a.mu.Unlock()
	if ok {
		a.hub.Send(map[string]any{"type": "drop", "id": id})
	}
}

func (a *App) put(l Line) {
	a.mu.Lock()
	if old := a.lines[l.ID]; old != nil {
		if old.Final {
			a.mu.Unlock()
			return
		}
	} else {
		i := len(a.order)
		for i > 0 && a.lines[a.order[i-1]].At > l.At {
			i--
		}
		a.order = append(a.order[:i], append([]int{l.ID}, a.order[i:]...)...)
	}
	if l.Who == "other" && l.Final {
		a.enrich(&l)
	}
	a.lines[l.ID] = &l
	tr := l.Final && l.Who == "other" && a.set.Translate
	c := l
	a.mu.Unlock()
	a.hub.Send(map[string]any{"type": "line", "line": c})
	if tr {
		a.queueTranslate(l.ID)
	}
}

func (a *App) enrich(l *Line) {
	l.Q = questionKind(l.Text, a.set.Names)
	if l.Q >= 1 {
		l.Cards = matchNotes(a.cards, l.Text)
	}
}

func (a *App) queueTranslate(id int) {
	if !a.models.Has("mt") {
		return
	}
	select {
	case a.trans <- id:
	default:
	}
}

func (a *App) translateLoop() {
	for id := range a.trans {
		a.mu.Lock()
		l := a.lines[id]
		if l == nil || l.Zh != "" || l.Who != "other" {
			a.mu.Unlock()
			continue
		}
		text := l.Text
		a.mu.Unlock()
		zh, err := a.toChinese(text)
		if err != nil {
			logf("translate: %v", err)
			zh = ""
		}
		a.mu.Lock()
		if l := a.lines[id]; l != nil && zh != "" {
			l.Zh = zh
			c := *l
			a.mu.Unlock()
			a.hub.Send(map[string]any{"type": "line", "line": c})
		} else {
			a.mu.Unlock()
			if err != nil {
				a.toast("这句没翻出来：" + err.Error())
			}
		}
	}
}

func (a *App) toChinese(text string) (string, error) {
	ctx, c := context.WithTimeout(context.Background(), 4*time.Minute)
	defer c()
	return a.mt.Ask(ctx, "", "将以下文本翻译为中文，注意只需要输出翻译后的结果，不要额外解释：\n"+text, chatOpt{maxTokens: 400, temp: 0})
}

func (a *App) toEnglish(text string) (string, error) {
	ctx, c := context.WithTimeout(context.Background(), 4*time.Minute)
	defer c()
	return a.mt.Ask(ctx, "", "Translate the following text into English.\nNote that you should only output the translated result without any additional explanation:\n"+text, chatOpt{maxTokens: 300, temp: 0})
}

func (a *App) Relabel(id int, who string) {
	a.mu.Lock()
	l := a.lines[id]
	if l == nil || (who != "me" && who != "other") {
		a.mu.Unlock()
		return
	}
	l.Who, l.Sure, l.Q, l.Cards = who, true, 0, nil
	if who == "other" {
		a.enrich(l)
	}
	c := *l
	tr := who == "other" && l.Zh == "" && a.set.Translate
	a.mu.Unlock()
	a.hub.Send(map[string]any{"type": "line", "line": c})
	if tr {
		a.queueTranslate(id)
	}
}

func (a *App) Clear() {
	a.mu.Lock()
	a.lines, a.order, a.analysis, a.upto = map[int]*Line{}, nil, nil, 0
	a.mu.Unlock()
	a.hub.Send(map[string]any{"type": "clear"})
	a.pushState()
}

// ---- recording the voice sample ----

type enrolling struct {
	cap  *Capture
	seg  *Segmenter
	mu   sync.Mutex
	good []float32
	peak float64
}

func (a *App) EnrollStart() error {
	a.Stop()
	v, err := newVAD()
	if err != nil {
		return err
	}
	e := &enrolling{}
	e.seg = &Segmenter{vad: v, NewID: func() int { return 0 }}
	e.seg.Emit = func(g Segment) {
		if g.Final {
			x := g.Samples
			if n := len(x) - endPause + rate/10; n > 0 && n < len(x) {
				x = x[:n]
			}
			e.good = append(e.good, x...)
		}
	}
	c, err := openCapture("mic", a.set.Mic, func(x []float32) {
		e.mu.Lock()
		e.peak = max(e.peak*0.9, rms(x))
		e.seg.Push(x)
		secs := float64(len(e.good)+len(e.seg.seg)) / rate
		p := e.peak
		e.mu.Unlock()
		a.hub.Send(map[string]any{"type": "enroll", "secs": secs, "mic": p})
	})
	if err != nil {
		return fmt.Errorf("打不开麦克风。请看 Windows 设置 > 隐私和安全性 > 麦克风（%v）", err)
	}
	e.cap = c
	a.mu.Lock()
	a.enroll = e
	a.mu.Unlock()
	a.pushState()
	return nil
}

func (a *App) EnrollStop(keep bool) error {
	a.mu.Lock()
	e := a.enroll
	a.enroll = nil
	a.mu.Unlock()
	if e == nil {
		return nil
	}
	defer a.pushState()
	e.cap.Close()
	e.mu.Lock()
	defer e.mu.Unlock()
	e.seg.Flush()
	sherpa.DeleteVoiceActivityDetector(e.seg.vad)
	if !keep {
		return nil
	}
	p, err := a.spk.makeProfile(e.good)
	e.good = nil
	if err != nil {
		return err
	}
	if err := writeJSON("voice.json", p); err != nil {
		return err
	}
	a.mu.Lock()
	a.voice = p
	a.mu.Unlock()
	return nil
}

func (a *App) DeleteVoice() {
	os.Remove("voice.json")
	a.mu.Lock()
	a.voice = nil
	a.mu.Unlock()
	a.pushState()
}

// ---- analysis ----

type Analysis struct {
	Points    []string `json:"points"`
	Decisions []string `json:"decisions"`
	ToMe      []string `json:"to_me"`
	MyTodo    []string `json:"my_todo"`
	Others    []string `json:"others_todo"`
	Open      []string `json:"open"`
	At        string   `json:"at"`
}

func listSchema(keys ...string) any {
	props := map[string]any{}
	for _, k := range keys {
		props[k] = map[string]any{"type": "array", "maxItems": 8, "items": map[string]any{"type": "string", "maxLength": 160}}
	}
	return map[string]any{"type": "object", "properties": props, "required": keys, "additionalProperties": false}
}

func (a *App) transcript(from int) (string, int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var b strings.Builder
	n := from
	for n < len(a.order) {
		l := a.lines[a.order[n]]
		if !l.Final || b.Len() > 7000 {
			break
		}
		who := "Other"
		if l.Who == "me" {
			who = "Me"
		}
		fmt.Fprintf(&b, "%s: %s\n", who, l.Text)
		n++
	}
	return b.String(), n
}

const analysisPrompt = `你在帮"我"整理一场会议。记录里 Me 是我，Other 是其他人（可能不止一个人）。记录是机器听写的，会有错字。
只写记录里真的说过的内容，不要猜，不要补充。全部用简短的中文写，人名、项目名、数字和日期照原文。没有就留空数组。
points：讨论的要点。decisions：已经定下来的事。to_me：别人问我的问题或要我回应的事，写明我答了没有。my_todo：我要做的事，带上日期。others_todo：别人要做的事。open：还没定的事。`

func (a *App) Analyse() error {
	if !a.models.Has("chat") {
		return fmt.Errorf("要先下载“会议分析”模型")
	}
	if !a.busyAI.CompareAndSwap(false, true) {
		return fmt.Errorf("还在分析上一段，请等一下")
	}
	defer a.busyAI.Store(false)
	a.hub.Send(map[string]any{"type": "ai", "busy": "analysis"})
	defer a.hub.Send(map[string]any{"type": "ai", "busy": ""})
	for {
		text, n := a.transcript(a.upto)
		if text == "" {
			if a.analysis == nil {
				return fmt.Errorf("还没有内容可以分析")
			}
			return nil
		}
		user := "新的会议记录：\n" + text
		a.mu.Lock()
		prev, gen := a.analysis, len(a.order)
		a.mu.Unlock()
		if prev != nil {
			b, _ := json.Marshal(prev)
			user = "到目前为止的整理：\n" + string(b) + "\n\n" + user + "\n请把新内容并进去，输出更新后的完整整理，相同的合并，已经改变的按新的写。"
		}
		ctx, c := context.WithTimeout(context.Background(), 10*time.Minute)
		out, err := a.chat.Ask(ctx, analysisPrompt, user, chatOpt{maxTokens: 1400, temp: 0.2, schema: listSchema("points", "decisions", "to_me", "my_todo", "others_todo", "open")})
		c()
		if err != nil {
			return err
		}
		var r Analysis
		if err := json.Unmarshal([]byte(out), &r); err != nil {
			return fmt.Errorf("分析结果不完整，请再点一次")
		}
		r.At = time.Now().Format("15:04")
		a.mu.Lock()
		if len(a.order) < gen { // cleared meanwhile
			a.mu.Unlock()
			return nil
		}
		a.analysis, a.upto = &r, n
		a.mu.Unlock()
		a.hub.Send(map[string]any{"type": "analysis", "analysis": r})
	}
}

func (a *App) autoLoop() {
	for range time.Tick(3 * time.Minute) {
		a.mu.Lock()
		ok := a.listening && a.set.Auto && len(a.order)-a.upto >= 6
		a.mu.Unlock()
		if ok && a.models.Has("chat") {
			if err := a.Analyse(); err != nil {
				logf("auto analysis: %v", err)
			}
		}
	}
}

func (a *App) recent(chars int) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := ""
	for i := len(a.order) - 1; i >= 0 && len(s) < chars; i-- {
		l := a.lines[a.order[i]]
		who := "Other"
		if l.Who == "me" {
			who = "Me"
		}
		s = who + ": " + l.Text + "\n" + s
	}
	return s
}

type Pair struct {
	En string `json:"en"`
	Zh string `json:"zh"`
}

func pairSchema(n int) any {
	return map[string]any{"type": "object", "required": []string{"items"}, "additionalProperties": false, "properties": map[string]any{
		"items": map[string]any{"type": "array", "minItems": n, "maxItems": n, "items": map[string]any{"type": "object", "required": []string{"en", "zh"}, "additionalProperties": false,
			"properties": map[string]any{"en": map[string]any{"type": "string", "maxLength": 200}, "zh": map[string]any{"type": "string", "maxLength": 120}}}}}}
}

func (a *App) pairs(system, user string, n int) ([]Pair, error) {
	if !a.models.Has("chat") {
		return nil, fmt.Errorf("要先下载“会议分析”模型")
	}
	if !a.busyAI.CompareAndSwap(false, true) {
		return nil, fmt.Errorf("还在忙上一件，请等一下")
	}
	defer a.busyAI.Store(false)
	ctx, c := context.WithTimeout(context.Background(), 5*time.Minute)
	defer c()
	out, err := a.chat.Ask(ctx, system, user, chatOpt{maxTokens: 400, temp: 0.5, schema: pairSchema(n)})
	if err != nil {
		return nil, err
	}
	var r struct{ Items []Pair }
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		return nil, fmt.Errorf("结果不完整，请再点一次")
	}
	return r.Items, nil
}

// Questions suggests things to ASK about what others said. It never writes an
// answer to a question that was put to the user.
func (a *App) Questions() ([]Pair, error) {
	t := a.recent(2500)
	if t == "" {
		return nil, fmt.Errorf("还没有内容，先让会议进行一会儿")
	}
	return a.pairs(`You help "Me", a non-native English speaker, join a meeting. From the transcript, write 2 short follow-up questions that Me could ask the others about what THEY said: to clarify, confirm a date or number, or offer help. Each must be natural spoken English, under 18 words. Do not answer any question that was put to Me and do not invent facts about Me. "zh" is the Chinese meaning.`, t, 2)
}

func (a *App) Polish(zh string) ([]Pair, error) {
	return a.pairs(`The user types a point in Chinese (sometimes mixed with English) that they want to say in a meeting. Give 2 ways to say exactly that point in natural spoken English: first short and direct, then a little softer. Under 25 words each. Keep names and numbers. Add nothing they did not say. "zh" is a short Chinese note on the tone.`, zh, 2)
}

type Feedback struct {
	Good   []string `json:"good"`
	Better []string `json:"better"`
	Missed []string `json:"missed"`
}

func (a *App) Review(q, points, answer string) (*Feedback, error) {
	if !a.models.Has("chat") {
		return nil, fmt.Errorf("要先下载“会议分析”模型")
	}
	if !a.busyAI.CompareAndSwap(false, true) {
		return nil, fmt.Errorf("还在忙上一件，请等一下")
	}
	defer a.busyAI.Store(false)
	ctx, c := context.WithTimeout(context.Background(), 5*time.Minute)
	defer c()
	sys := `你是面试练习的教练。用户在排练，刚用英文口头回答了一道题，文字是机器听写的，不要挑听写的错字。用简短的中文点评：good 是说得好的地方，better 是下次怎么改（具体到哪一句、可以换成哪句英文），missed 是他自己准备的要点里没讲到的。每项最多 3 条。不要编造他的经历。`
	out, err := a.chat.Ask(ctx, sys, "题目："+q+"\n\n他准备的要点：\n"+points+"\n\n他的回答：\n"+answer, chatOpt{maxTokens: 600, temp: 0.3, schema: listSchema("good", "better", "missed")})
	if err != nil {
		return nil, err
	}
	var f Feedback
	if err := json.Unmarshal([]byte(out), &f); err != nil {
		return nil, fmt.Errorf("点评不完整，请再点一次")
	}
	return &f, nil
}

// Cue gives short real-time prompts for an interview question the user is
// being asked. It only organises the question, the user's own prepared
// points and facts from the user's notes; it must not invent experience
// or write a full answer to read aloud.
func (a *App) Cue(question, points string) ([]string, error) {
	if !a.models.Has("chat") {
		return nil, fmt.Errorf("要先下载“会议分析”模型")
	}
	if !a.busyAI.CompareAndSwap(false, true) {
		return nil, fmt.Errorf("还在忙上一件，请等一下")
	}
	defer a.busyAI.Store(false)
	a.mu.Lock()
	cards := matchNotes(a.cards, question)
	a.mu.Unlock()
	var facts []string
	for _, c := range cards {
		facts = append(facts, c.Facts...)
	}
	ctx, c := context.WithTimeout(context.Background(), 2*time.Minute)
	defer c()
	sys := `你是面试实时提示助手。用户正在被问一道英文面试题，需要简短提示帮他组织回答。输出 cues 数组，3 到 5 条，每条一句中文要点，可带一个关键英文短语。只能用题目、他准备的要点和他的资料里的事实，不要编造他的经历、数字或公司信息；资料里没有的就提示他举自己的例子。不要写完整的逐字稿答案。`
	user := "题目：" + question + "\n\n他准备的要点：\n" + points + "\n\n他的资料：\n" + strings.Join(facts, "\n")
	out, err := a.chat.Ask(ctx, sys, user, chatOpt{maxTokens: 400, temp: 0.3, schema: listSchema("cues")})
	if err != nil {
		return nil, err
	}
	var r struct {
		Cues []string `json:"cues"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil || len(r.Cues) == 0 {
		return nil, fmt.Errorf("提示不完整，请再点一次")
	}
	return r.Cues, nil
}
