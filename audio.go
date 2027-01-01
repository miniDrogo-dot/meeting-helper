package main

import (
	"errors"
	"math"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/gen2brain/malgo"
)

const rate = 16000

// Capture is one audio source: the microphone ("mic") or the computer's own
// sound output ("pc"). Audio only ever goes to the callback, never to disk.
type Capture struct {
	name     string
	devName  string
	cb       func([]float32)
	mu       sync.Mutex
	dev      *malgo.Device
	last     time.Time // when samples (real or filler) last arrived
	quit     chan struct{}
	done     chan struct{}
	stopped  atomic.Bool
	broken   atomic.Bool
	errorMsg atomic.Value
}

var audioCtx *malgo.AllocatedContext

func initAudio() error {
	ctx, err := malgo.InitContext(audioBackends(), malgo.ContextConfig{}, nil)
	if err != nil {
		return err
	}
	audioCtx = ctx
	return nil
}

func listDevices(kind malgo.DeviceType) []string {
	out := []string{}
	if audioCtx == nil {
		return out
	}
	infos, err := audioCtx.Devices(kind)
	if err != nil {
		return out
	}
	for _, d := range infos {
		out = append(out, d.Name())
	}
	return out
}

func findDevice(kind malgo.DeviceType, name string) *malgo.DeviceID {
	if name == "" {
		return nil
	}
	infos, err := audioCtx.Devices(kind)
	if err != nil {
		return nil
	}
	for _, d := range infos {
		if d.Name() == name {
			id := d.ID
			return &id
		}
	}
	return nil
}

func openCapture(name, devName string, cb func([]float32)) (*Capture, error) {
	if audioCtx == nil {
		return nil, errors.New("声音系统没有准备好")
	}
	c := &Capture{name: name, devName: devName, cb: cb, quit: make(chan struct{}), done: make(chan struct{})}
	if err := c.open(); err != nil {
		return nil, err
	}
	go c.watch()
	return c, nil
}

func (c *Capture) open() error {
	cfg, err := captureConfig(c.name, c.devName)
	if err != nil {
		return err
	}
	cfg.Capture.Format = malgo.FormatF32
	cfg.Capture.Channels = 1
	cfg.SampleRate = rate
	cfg.PeriodSizeInMilliseconds = 30
	onData := func(_, in []byte, frames uint32) {
		n := len(in) / 4
		if n == 0 {
			return
		}
		src := unsafe.Slice((*float32)(unsafe.Pointer(&in[0])), n)
		buf := make([]float32, n)
		copy(buf, src)
		c.push(buf)
	}
	dev, err := malgo.InitDevice(audioCtx.Context, cfg, malgo.DeviceCallbacks{Data: onData, Stop: func() { c.broken.Store(true) }})
	if err != nil {
		return err
	}
	if err := dev.Start(); err != nil {
		dev.Uninit()
		return err
	}
	c.mu.Lock()
	c.dev = dev
	c.last = time.Now()
	c.mu.Unlock()
	c.broken.Store(false)
	return nil
}

func (c *Capture) push(b []float32) {
	if c.stopped.Load() {
		return
	}
	c.mu.Lock()
	c.last = time.Now()
	c.mu.Unlock()
	c.cb(b)
}

// watch does two jobs. Windows delivers nothing from the output device while
// nothing is playing, so silence is filled in to let the last sentence finish.
// And when a headset is unplugged it reopens the default device.
func (c *Capture) watch() {
	defer close(c.done)
	t := time.NewTicker(100 * time.Millisecond)
	defer t.Stop()
	var retry time.Time
	for {
		select {
		case <-c.quit:
			return
		case <-t.C:
		}
		c.mu.Lock()
		gap := time.Since(c.last)
		c.mu.Unlock()
		if gap > 250*time.Millisecond {
			n := int(gap.Seconds() * rate)
			if n > rate {
				n = rate
			}
			c.push(make([]float32, n))
		}
		if c.broken.Load() && !c.stopped.Load() && time.Since(retry) > 2*time.Second {
			retry = time.Now()
			c.mu.Lock()
			d := c.dev
			c.dev = nil
			c.mu.Unlock()
			if d != nil {
				d.Uninit()
			}
			if err := c.open(); err != nil {
				c.broken.Store(true)
				logf("reopen %s failed: %v", c.name, err)
			} else {
				logf("reopened %s", c.name)
			}
		}
	}
}

func (c *Capture) Close() {
	if c == nil || c.stopped.Swap(true) {
		return
	}
	close(c.quit)
	<-c.done
	c.mu.Lock()
	d := c.dev
	c.dev = nil
	c.mu.Unlock()
	if d != nil {
		d.Uninit()
	}
}

func rms(x []float32) float64 {
	if len(x) == 0 {
		return 0
	}
	var s float64
	for _, v := range x {
		s += float64(v) * float64(v)
	}
	return math.Sqrt(s / float64(len(x)))
}
