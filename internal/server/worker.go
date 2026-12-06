package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"gallery/internal/store"
)

type pool struct {
	name  string
	types []string
	n     int
	wake  chan struct{}
	max   map[string]int // max attempts per job type
	run   func(ctx context.Context, j *store.Job) error
}

func (s *Server) startPools(ctx context.Context) {
	light := &pool{name: "light", types: []string{"ingest"}, n: s.cfg.LightWorkers, wake: make(chan struct{}, 256), max: map[string]int{"ingest": 2}}
	light.run = s.runIngest
	video := &pool{name: "video", types: []string{"transcode", "edit"}, n: s.cfg.VideoWorkers, wake: make(chan struct{}, 64), max: map[string]int{"transcode": 2, "edit": 1}}
	video.run = func(ctx context.Context, j *store.Job) error {
		if j.Type == "edit" {
			return s.runEdit(ctx, j)
		}
		return s.runTranscode(ctx, j)
	}
	s.pools = []*pool{light, video}
	if s.ai.Enabled() {
		aip := &pool{name: "ai", types: []string{"ai"}, n: s.cfg.AIWorkers, wake: make(chan struct{}, 256), max: map[string]int{"ai": 4}}
		aip.run = s.runAI
		s.pools = append(s.pools, aip)
	}
	for _, p := range s.pools {
		for i := 0; i < p.n; i++ {
			go s.worker(ctx, p)
		}
		logf("worker pool %q: %d workers (%v)", p.name, p.n, p.types)
	}
}

// enqueue stores a job and wakes the matching pool.
func (s *Server) enqueue(ctx context.Context, typ string, mediaID int64, payload string, prio int) (int64, error) {
	id, err := s.st.EnqueueJob(ctx, typ, mediaID, payload, prio)
	if err != nil {
		return 0, err
	}
	for _, p := range s.pools {
		for _, t := range p.types {
			if t == typ {
				select {
				case p.wake <- struct{}{}:
				default:
				}
			}
		}
	}
	return id, nil
}

func (s *Server) worker(ctx context.Context, p *pool) {
	for ctx.Err() == nil {
		j, err := s.st.ClaimJob(ctx, p.types)
		if errors.Is(err, store.ErrNotFound) {
			select {
			case <-ctx.Done():
				return
			case <-p.wake:
			case <-time.After(2 * time.Second):
			}
			continue
		}
		if err != nil {
			logf("claim job: %v", err)
			time.Sleep(time.Second)
			continue
		}
		s.runJob(ctx, p, j)
	}
}

func jobTimeout(t string) time.Duration {
	switch t {
	case "transcode", "edit":
		return 6 * time.Hour
	case "ai":
		return 5 * time.Minute
	}
	return 15 * time.Minute
}

type jobEvent struct {
	ID       int64   `json:"id"`
	Type     string  `json:"type"`
	MediaID  int64   `json:"media_id"`
	Status   string  `json:"status"`
	Progress float64 `json:"progress"`
	Error    string  `json:"error,omitempty"`
	Result   int64   `json:"result,omitempty"` // new media id for edits
}

func (s *Server) runJob(ctx context.Context, p *pool, j *store.Job) {
	jctx, cancel := context.WithTimeout(ctx, jobTimeout(j.Type))
	defer cancel()
	if j.Type != "ingest" && j.Type != "ai" {
		s.broker.Publish("job", jobEvent{ID: j.ID, Type: j.Type, MediaID: j.MediaID, Status: "running"})
	}
	var err error
	func() {
		defer func() {
			if v := recover(); v != nil {
				err = fmt.Errorf("panic: %v", v)
			}
		}()
		err = p.run(jctx, j)
	}()
	if err == nil {
		s.st.FinishJob(ctx, j.ID)
		if j.Type != "ingest" && j.Type != "ai" {
			s.broker.Publish("job", jobEvent{ID: j.ID, Type: j.Type, MediaID: j.MediaID, Status: "done", Progress: 1, Result: s.takeResult(j.ID)})
		}
		return
	}
	if ctx.Err() != nil {
		return // shutting down; job is reset to queued on next start
	}
	logf("job %d (%s media=%d) failed: %v", j.ID, j.Type, j.MediaID, err)
	retry, _ := s.st.FailJob(ctx, j.ID, err.Error(), j.Attempts, p.max[j.Type])
	if !retry {
		if j.Type == "ingest" && j.MediaID > 0 {
			s.st.SetStatus(ctx, j.MediaID, "failed", err.Error())
			if m, e := s.st.GetMedia(ctx, j.MediaID); e == nil {
				s.broker.Publish("media.updated", m.Item())
			}
		}
		if j.Type == "ai" && j.MediaID > 0 {
			s.st.SetAIStatus(ctx, j.MediaID, "failed")
		}
		s.broker.Publish("job", jobEvent{ID: j.ID, Type: j.Type, MediaID: j.MediaID, Status: "failed", Error: err.Error()})
	}
}

// ---- progress + results from running jobs ------------------------------------

var results sync.Map // job id -> new media id

func (s *Server) setResult(jobID, mediaID int64) { results.Store(jobID, mediaID) }
func (s *Server) takeResult(jobID int64) int64 {
	if v, ok := results.LoadAndDelete(jobID); ok {
		return v.(int64)
	}
	return 0
}

// progressFn returns a throttled progress publisher.
func (s *Server) progressFn(j *store.Job) func(float64) {
	var last time.Time
	return func(p float64) {
		if time.Since(last) < 400*time.Millisecond && p < 1 {
			return
		}
		last = time.Now()
		s.broker.Publish("job", jobEvent{ID: j.ID, Type: j.Type, MediaID: j.MediaID, Status: "running", Progress: p})
	}
}

func decode(payload string, v any) error {
	if payload == "" {
		return nil
	}
	return json.Unmarshal([]byte(payload), v)
}
