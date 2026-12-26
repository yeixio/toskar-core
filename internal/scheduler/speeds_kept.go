package scheduler

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"time"
)

const (
	// keptSpeeds is how many of the latest measurements outlast a restart:
	// enough to predict from, few enough that a day's answers outweigh them.
	keptSpeeds = 8
	// keptFor is how long a speed is kept without a new measurement.
	keptFor = 30 * 24 * time.Hour
)

// keptRate is how fast one computer ran one model, as Save writes it.
type keptRate struct {
	Node    string    `json:"node"`
	Model   string    `json:"model"`
	Prefill []float64 `json:"prefill,omitempty"`
	Decode  []float64 `json:"decode,omitempty"`
	At      time.Time `json:"at"`
}

// Save writes the latest speeds to path when there are new ones, so that
// a benchmark or a day's answers still count after a restart (#1707).
func (s *Speeds) Save(path string) error {
	s.mu.Lock()
	if !s.changed {
		s.mu.Unlock()
		return nil
	}
	s.changed = false
	kept := []keptRate{}
	for k, r := range s.rates {
		if r.at.IsZero() {
			continue
		}
		kept = append(kept, keptRate{Node: k.node, Model: k.model, Prefill: latest(r.prefill.values), Decode: latest(r.decode.values), At: r.at})
	}
	s.mu.Unlock()

	err := writeKept(path, kept)
	if err != nil {
		s.mu.Lock()
		s.changed = true
		s.mu.Unlock()
	}
	return err
}

func writeKept(path string, kept []keptRate) error {
	b, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Load adds the speeds Save wrote to path, without those measured too long
// ago. A file that isn't there is no error.
func (s *Speeds) Load(path string) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var kept []keptRate
	if err := json.Unmarshal(b, &kept); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.init()
	for _, k := range kept {
		if k.Node == "" || k.Model == "" || time.Since(k.At) > keptFor {
			continue
		}
		s.rates[speedKey{k.Node, k.Model}] = &rateWindows{
			prefill: window{latest(k.Prefill)}, decode: window{latest(k.Decode)}, at: k.At,
		}
	}
	return nil
}

// Forget drops every speed. The next Save writes none.
func (s *Speeds) Forget() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rates, s.outputs, s.hits, s.changed = nil, nil, nil, true
}

func latest(v []float64) []float64 {
	return append([]float64(nil), v[max(0, len(v)-keptSpeeds):]...)
}
