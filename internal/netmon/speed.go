package netmon

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// SpeedTest measures the bandwidth actually available, by moving data to and from a
// test server for a few seconds each way. It uses real data, so it only runs on request.
type SpeedTest struct {
	Base    string // test server, default Cloudflare's speed test
	Client  *http.Client
	DownFor time.Duration
	UpFor   time.Duration
	WarmUp  time.Duration // ignored at the start of the download while it ramps up
	UpChunk int           // size of each upload; smaller suits a short test on a slow line
}

// SpeedResult is in bits per second, plus the data the test used.
type SpeedResult struct {
	Down, Up float64
	Used     uint64
}

// DefaultSpeedTest uses Cloudflare's public speed test endpoints.
func DefaultSpeedTest() SpeedTest {
	return SpeedTest{Base: "https://speed.cloudflare.com", Client: &http.Client{},
		DownFor: 8 * time.Second, UpFor: 6 * time.Second, WarmUp: 1500 * time.Millisecond, UpChunk: 1_000_000}
}

// LightSpeedTest is shorter and uses about half the data, for the scheduled checks.
func LightSpeedTest() SpeedTest {
	s := DefaultSpeedTest()
	s.DownFor, s.UpFor, s.UpChunk = 4*time.Second, 3*time.Second, 256_000
	return s
}

const (
	streams   = 4
	downChunk = 10_000_000
)

// Run measures download, then upload.
func (s SpeedTest) Run(ctx context.Context) (SpeedResult, error) {
	var r SpeedResult
	down, used, err := s.download(ctx)
	r.Used += used
	if err != nil {
		return r, fmt.Errorf("download: %w", err)
	}
	r.Down = down
	up, used, err := s.upload(ctx)
	r.Used += used
	if err != nil {
		return r, fmt.Errorf("upload: %w", err)
	}
	r.Up = up
	return r, nil
}

type firstError struct {
	mu  sync.Mutex
	err error
}

func (f *firstError) set(e error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err == nil {
		f.err = e
	}
}

func (s SpeedTest) do(req *http.Request) (*http.Response, error) {
	resp, err := s.Client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("test server replied %s", resp.Status)
	}
	return resp, nil
}

func (s SpeedTest) download(parent context.Context) (float64, uint64, error) {
	ctx, cancel := context.WithTimeout(parent, s.DownFor)
	defer cancel()
	var total, counted atomic.Uint64
	var fail firstError
	var wg sync.WaitGroup
	start := time.Now()
	for i := 0; i < streams; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			buf := make([]byte, 64<<10)
			for ctx.Err() == nil {
				req, _ := http.NewRequestWithContext(ctx, http.MethodGet, s.Base+"/__down?bytes="+strconv.Itoa(downChunk), nil)
				resp, err := s.do(req)
				if err != nil {
					if ctx.Err() == nil {
						fail.set(err)
					}
					return
				}
				for {
					n, err := resp.Body.Read(buf)
					total.Add(uint64(n))
					if time.Since(start) >= s.WarmUp {
						counted.Add(uint64(n))
					}
					if err != nil {
						if err != io.EOF && ctx.Err() == nil {
							fail.set(err)
							resp.Body.Close()
							return
						}
						break
					}
				}
				resp.Body.Close()
			}
		}()
	}
	wg.Wait()
	secs := (time.Since(start) - s.WarmUp).Seconds()
	if parent.Err() != nil {
		return 0, total.Load(), parent.Err()
	}
	if counted.Load() == 0 || secs <= 0 {
		if fail.err != nil {
			return 0, total.Load(), fail.err
		}
		return 0, total.Load(), fmt.Errorf("no data received")
	}
	return float64(counted.Load()) * 8 / secs, total.Load(), nil
}

func (s SpeedTest) upload(parent context.Context) (float64, uint64, error) {
	ctx, cancel := context.WithTimeout(parent, s.UpFor)
	defer cancel()
	chunk := s.UpChunk
	if chunk <= 0 {
		chunk = 1_000_000
	}
	body := make([]byte, chunk)
	var total atomic.Uint64
	var last atomic.Int64 // when the latest chunk finished
	var fail firstError
	var wg sync.WaitGroup
	start := time.Now()
	for i := 0; i < streams; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				req, _ := http.NewRequestWithContext(ctx, http.MethodPost, s.Base+"/__up", bytes.NewReader(body))
				req.Header.Set("Content-Type", "application/octet-stream")
				resp, err := s.do(req)
				if err != nil {
					if ctx.Err() == nil {
						fail.set(err)
					}
					return
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				total.Add(uint64(chunk))
				last.Store(int64(time.Since(start)))
			}
		}()
	}
	wg.Wait()
	if parent.Err() != nil {
		return 0, total.Load(), parent.Err()
	}
	secs := time.Duration(last.Load()).Seconds()
	if total.Load() == 0 || secs <= 0 {
		if fail.err != nil {
			return 0, 0, fail.err
		}
		return 0, 0, fmt.Errorf("upload too slow to measure")
	}
	return float64(total.Load()) * 8 / secs, total.Load(), nil
}
