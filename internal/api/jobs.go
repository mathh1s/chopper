package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

// Imports and stem splits run for minutes, longer than any proxy in front will
// hold a silent request open. They run here instead and the client polls.

const jobKeep = time.Hour

type job struct {
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
	Result any    `json:"result,omitempty"`
	ended  time.Time
}

type jobs struct {
	mu sync.Mutex
	m  map[string]*job
}

func newJobs() *jobs { return &jobs{m: map[string]*job{}} }

// start runs fn detached from the request, so a dropped connection does not
// kill the yt-dlp or demucs process underneath it.
func (j *jobs) start(fn func(ctx context.Context) (any, error)) (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	id := hex.EncodeToString(b)

	j.mu.Lock()
	j.prune()
	j.m[id] = &job{Status: "running"}
	j.mu.Unlock()

	go func() {
		res, err := fn(context.Background())
		j.mu.Lock()
		defer j.mu.Unlock()
		jb := j.m[id]
		jb.ended = time.Now()
		if err != nil {
			jb.Status = "failed"
			jb.Error = err.Error()
			return
		}
		jb.Status = "done"
		jb.Result = res
	}()
	return id, nil
}

func (j *jobs) get(id string) (job, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	jb, ok := j.m[id]
	if !ok {
		return job{}, false
	}
	return *jb, true
}

func (j *jobs) prune() {
	for id, jb := range j.m {
		if !jb.ended.IsZero() && time.Since(jb.ended) > jobKeep {
			delete(j.m, id)
		}
	}
}

func (a *API) getJob(w http.ResponseWriter, r *http.Request) {
	jb, found := a.jobs.get(r.PathValue("id"))
	if !found {
		fail(w, http.StatusNotFound, "That job is gone. The server probably restarted, try again.")
		return
	}
	ok(w, jb)
}

func (a *API) accepted(w http.ResponseWriter, id string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]string{"job": id})
}
