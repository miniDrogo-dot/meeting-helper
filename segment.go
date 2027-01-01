package main

import (
	"errors"

	sherpa "github.com/k2-fsa/sherpa-onnx-go/v2/sherpa_onnx"
)

const win = 512 // 32 ms, the window the voice detector works in

func newVAD() (*sherpa.VoiceActivityDetector, error) {
	cfg := sherpa.VadModelConfig{SampleRate: rate, NumThreads: 1, Provider: "cpu"}
	cfg.SileroVad = sherpa.SileroVadModelConfig{Model: "assets/silero_vad.onnx", Threshold: 0.5,
		MinSilenceDuration: 0.1, MinSpeechDuration: 0.1, WindowSize: win, MaxSpeechDuration: 600}
	v := sherpa.NewVoiceActivityDetector(&cfg, 60)
	if v == nil {
		return nil, errors.New("语音检测模型打不开")
	}
	return v, nil
}

// Segment is a stretch of speech between two pauses.
type Segment struct {
	ID      int
	Start   int64 // in samples since listening began
	Samples []float32
	Final   bool
}

// Segmenter cuts a live stream into sentences at the pauses.
type Segmenter struct {
	vad      *sherpa.VoiceActivityDetector
	rest     []float32
	pre      []float32
	seg      []float32
	segStart int64
	pos      int64
	in       bool
	id       int
	silent   int
	since    int
	Speaking bool
	NewID    func() int
	Emit     func(Segment)
	Voice    func(pos int64, speaking bool)
}

const (
	preRoll    = rate * 4 / 10
	endPause   = rate * 45 / 100
	longSeg    = rate * 11
	longPause  = rate * 12 / 100
	maxSeg     = rate * 18
	partialGap = rate * 7 / 10
)

func (s *Segmenter) Push(x []float32) {
	s.rest = append(s.rest, x...)
	for len(s.rest) >= win {
		w := s.rest[:win]
		s.step(w)
		s.rest = s.rest[win:]
	}
	if cap(s.rest) > 1<<16 {
		s.rest = append([]float32(nil), s.rest...)
	}
}

func (s *Segmenter) step(w []float32) {
	s.vad.AcceptWaveform(w)
	for !s.vad.IsEmpty() {
		s.vad.Pop()
	}
	sp := s.vad.IsSpeech()
	s.Speaking = sp
	if s.Voice != nil {
		s.Voice(s.pos, sp)
	}
	s.pos += win
	if !s.in {
		s.pre = append(s.pre, w...)
		if len(s.pre) > preRoll {
			s.pre = append([]float32(nil), s.pre[len(s.pre)-preRoll:]...)
		}
		if sp {
			s.begin(append([]float32(nil), s.pre...))
			s.pre = nil
		}
		return
	}
	s.seg = append(s.seg, w...)
	s.since += win
	if sp {
		s.silent = 0
	} else {
		s.silent += win
	}
	n := len(s.seg)
	switch {
	case s.silent >= endPause:
		s.finish()
		s.in = false
	case (n >= longSeg && s.silent >= longPause) || n >= maxSeg:
		s.finish()
		s.begin(nil)
	case s.since >= partialGap && n > rate*8/10:
		s.since = 0
		s.Emit(Segment{ID: s.id, Start: s.segStart, Samples: append([]float32(nil), s.seg...)})
	}
}

func (s *Segmenter) begin(head []float32) {
	s.in = true
	s.id = s.NewID()
	s.seg = head
	s.segStart = s.pos - int64(len(head))
	s.silent, s.since = 0, 0
}

func (s *Segmenter) finish() {
	s.Emit(Segment{ID: s.id, Start: s.segStart, Samples: s.seg, Final: true})
	s.seg = nil
}

// Flush ends whatever is still open, when the person presses stop.
func (s *Segmenter) Flush() {
	if s.in && len(s.seg) > rate/3 {
		s.finish()
	}
	s.in = false
	s.vad.Reset()
}
