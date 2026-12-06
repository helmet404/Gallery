package server

import (
	"container/heap"
	"context"
	"math"
	"sync"

	"gallery/internal/store"
)

// embIndex is a brute-force cosine index over image embeddings. A personal library
// (even 200k photos × 512 dims) scores in well under a second.
type embIndex struct {
	mu   sync.RWMutex
	ids  []int64
	vecs [][]float32
	pos  map[int64]int
}

func newEmbIndex() *embIndex { return &embIndex{pos: map[int64]int{}} }

func normalize(v []float32) []float32 {
	var s float64
	for _, x := range v {
		s += float64(x) * float64(x)
	}
	if s == 0 {
		return v
	}
	inv := float32(1 / math.Sqrt(s))
	o := make([]float32, len(v))
	for i, x := range v {
		o[i] = x * inv
	}
	return o
}

func (e *embIndex) load(ctx context.Context, st *store.Store) {
	rows, err := st.AllEmbeddings(ctx)
	if err != nil {
		logf("embedding index load: %v", err)
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, r := range rows {
		e.setLocked(r.ID, r.Vec)
	}
	logf("embedding index: %d vectors", len(e.ids))
}

func (e *embIndex) setLocked(id int64, v []float32) {
	v = normalize(v)
	if i, ok := e.pos[id]; ok {
		e.vecs[i] = v
		return
	}
	e.pos[id] = len(e.ids)
	e.ids = append(e.ids, id)
	e.vecs = append(e.vecs, v)
}

func (e *embIndex) set(id int64, v []float32) {
	e.mu.Lock()
	e.setLocked(id, v)
	e.mu.Unlock()
}

func (e *embIndex) remove(ids []int64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, id := range ids {
		i, ok := e.pos[id]
		if !ok {
			continue
		}
		last := len(e.ids) - 1
		e.ids[i], e.vecs[i] = e.ids[last], e.vecs[last]
		e.pos[e.ids[i]] = i
		e.ids, e.vecs = e.ids[:last], e.vecs[:last]
		delete(e.pos, id)
	}
}

type scored struct {
	ID    int64
	Score float64
}

type minHeap []scored

func (h minHeap) Len() int           { return len(h) }
func (h minHeap) Less(i, j int) bool { return h[i].Score < h[j].Score }
func (h minHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *minHeap) Push(x any)        { *h = append(*h, x.(scored)) }
func (h *minHeap) Pop() any {
	old := *h
	n := len(old)
	x := old[n-1]
	*h = old[:n-1]
	return x
}

// search returns the top-k ids by cosine similarity, best first.
func (e *embIndex) search(q []float32, k int) []scored {
	q = normalize(q)
	e.mu.RLock()
	defer e.mu.RUnlock()
	h := &minHeap{}
	for i, v := range e.vecs {
		if len(v) != len(q) {
			continue
		}
		var d float32
		for j := range v {
			d += v[j] * q[j]
		}
		if h.Len() < k {
			heap.Push(h, scored{e.ids[i], float64(d)})
		} else if float64(d) > (*h)[0].Score {
			(*h)[0] = scored{e.ids[i], float64(d)}
			heap.Fix(h, 0)
		}
	}
	out := make([]scored, h.Len())
	for i := len(out) - 1; i >= 0; i-- {
		out[i] = heap.Pop(h).(scored)
	}
	return out
}
