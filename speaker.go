package main

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"sort"
	"sync"
	"time"

	sherpa "github.com/k2-fsa/sherpa-onnx-go/v2/sherpa_onnx"
)

// VoiceProfile is a list of numbers that describes a voice. The recording it
// came from is not kept, and the voice can't be played back from it.
type VoiceProfile struct {
	Vector  []float32 `json:"vector"`
	Seconds float64   `json:"seconds"`
	Self    float64   `json:"self"` // how alike the pieces of the sample were
	Made    string    `json:"made"`
}

type Speaker struct {
	mu sync.Mutex
	ex *sherpa.SpeakerEmbeddingExtractor
}

func newSpeaker() (*Speaker, error) {
	ex := sherpa.NewSpeakerEmbeddingExtractor(&sherpa.SpeakerEmbeddingExtractorConfig{Model: "assets/campplus.onnx", NumThreads: 2, Provider: "cpu"})
	if ex == nil {
		return nil, errors.New("声纹模型打不开")
	}
	return &Speaker{ex: ex}, nil
}

func (s *Speaker) Embed(x []float32) []float32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.ex.CreateStream()
	defer sherpa.DeleteOnlineStream(st)
	st.AcceptWaveform(rate, x)
	st.InputFinished()
	if !s.ex.IsReady(st) {
		return nil
	}
	return norm(s.ex.Compute(st))
}

func norm(v []float32) []float32 {
	var n float64
	for _, a := range v {
		n += float64(a) * float64(a)
	}
	if n == 0 {
		return v
	}
	n = math.Sqrt(n)
	o := make([]float32, len(v))
	for i, a := range v {
		o[i] = float32(float64(a) / n)
	}
	return o
}

func cosine(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var s float64
	for i := range a {
		s += float64(a[i]) * float64(b[i])
	}
	return s
}

func mean(vs [][]float32) []float32 {
	m := make([]float32, len(vs[0]))
	for _, v := range vs {
		for i, a := range v {
			m[i] += a
		}
	}
	return norm(m)
}

// makeProfile turns a sample (speech only) into a profile.
func (s *Speaker) makeProfile(x []float32) (*VoiceProfile, error) {
	const piece = 3 * rate
	if len(x) < 3*piece {
		return nil, errors.New("录到的说话声太少，请照着文字多读一会儿")
	}
	var vs [][]float32
	for i := 0; i+piece <= len(x); i += piece {
		if e := s.Embed(x[i : i+piece]); e != nil {
			vs = append(vs, e)
		}
	}
	if len(vs) < 3 {
		return nil, errors.New("这段录音用不了，请再录一次")
	}
	m := mean(vs)
	var keep [][]float32
	var sc []float64
	for _, v := range vs {
		if c := cosine(v, m); c > 0.45 {
			keep = append(keep, v)
			sc = append(sc, c)
		}
	}
	if len(keep) < 3 {
		return nil, errors.New("录音里的声音前后差别太大，可能有别人在说话或太吵，请再录一次")
	}
	sort.Float64s(sc)
	return &VoiceProfile{Vector: mean(keep), Seconds: float64(len(x)) / rate, Self: sc[len(sc)/2], Made: time.Now().Format("2006-01-02")}, nil
}

func loadProfile() *VoiceProfile {
	b, err := os.ReadFile("voice.json")
	if err != nil {
		return nil
	}
	var p VoiceProfile
	if json.Unmarshal(b, &p) != nil || len(p.Vector) == 0 {
		return nil
	}
	return &p
}

// splitTurns finds where one person stops and the other starts inside a
// stretch with no pause. It returns the cut points in samples.
func (s *Speaker) splitTurns(x []float32, me []float32, thr float64) []int {
	const w, hop = rate * 3 / 2, rate / 2
	if len(x) < 3*rate {
		return nil
	}
	var sc []float64
	for i := 0; i+w <= len(x); i += hop {
		sc = append(sc, cosine(s.Embed(x[i:i+w]), me))
	}
	// label each window, ignoring those near the line
	lab := make([]int, len(sc))
	for i, v := range sc {
		if v > thr+0.05 {
			lab[i] = 1
		} else if v < thr-0.1 {
			lab[i] = -1
		}
	}
	var cuts []int
	cur, lastSame := 0, 0
	for i, l := range lab {
		if l == 0 {
			continue
		}
		if cur == 0 {
			cur = l
		} else if l != cur {
			// believe a change only when the next clear window agrees, or it is the end
			ok := i == len(lab)-1
			for j := i + 1; j < len(lab) && j <= i+2; j++ {
				if lab[j] == l {
					ok = true
				} else if lab[j] == -l {
					break
				}
			}
			if !ok {
				continue
			}
			mid := ((lastSame+i)*hop + w) / 2
			cuts = append(cuts, quietest(x, mid, rate/2))
			cur = l
		}
		lastSame = i
	}
	var out []int
	prev := 0
	for _, c := range cuts {
		if c-prev >= rate*7/10 && len(x)-c >= rate*7/10 {
			out = append(out, c)
			prev = c
		}
	}
	return out
}

func quietest(x []float32, mid, span int) int {
	const f = rate / 50
	best, at := math.MaxFloat64, mid
	for i := max(0, mid-span); i+f <= min(len(x), mid+span); i += f / 2 {
		// prefer the middle a little, so a tie does not wander
		e := rms(x[i:i+f]) + 0.002*math.Abs(float64(i-mid))/float64(span)
		if e < best {
			best, at = e, i+f/2
		}
	}
	return at
}
