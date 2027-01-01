package main

import (
	"errors"
	"strings"
	"sync"

	sherpa "github.com/k2-fsa/sherpa-onnx-go/v2/sherpa_onnx"
)

// ASR turns speech into text. It is an interface so tests can use a stand-in.
type ASR interface{ Transcribe(x []float32) string }

type parakeet struct {
	mu  sync.Mutex
	rec *sherpa.OfflineRecognizer
}

const asrDir = "models/asr/"

func newASR(threads int) (ASR, error) {
	cfg := sherpa.OfflineRecognizerConfig{DecodingMethod: "greedy_search", MaxActivePaths: 4}
	cfg.FeatConfig = sherpa.FeatureConfig{SampleRate: rate, FeatureDim: 80}
	cfg.ModelConfig.Transducer = sherpa.OfflineTransducerModelConfig{
		Encoder: asrDir + "encoder.int8.onnx", Decoder: asrDir + "decoder.int8.onnx", Joiner: asrDir + "joiner.int8.onnx"}
	cfg.ModelConfig.Tokens = asrDir + "tokens.txt"
	cfg.ModelConfig.ModelType = "nemo_transducer"
	cfg.ModelConfig.NumThreads = threads
	cfg.ModelConfig.Provider = "cpu"
	r := sherpa.NewOfflineRecognizer(&cfg)
	if r == nil {
		return nil, errors.New("语音识别模型打不开，可能没有下载完整")
	}
	return &parakeet{rec: r}, nil
}

func (p *parakeet) Transcribe(x []float32) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	st := sherpa.NewOfflineStream(p.rec)
	defer sherpa.DeleteOfflineStream(st)
	st.AcceptWaveform(rate, x)
	p.rec.Decode(st)
	return strings.TrimSpace(st.GetResult().Text)
}
