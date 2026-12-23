package training

import (
	"context"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/share"
)

// pausingTrainer pauses for as long as the service tells it to.
type pausingTrainer struct{ fakeTrainer }

func (p *pausingTrainer) Run(ctx context.Context, spec RunSpec, update func(Update)) (RunResult, error) {
	left := 60
	at := Progress{Iter: 5, Iters: 10, RemainingSec: &left}
	update(Update{State: StateTraining, Detail: "Training", Progress: at})
	for _, want := range []bool{true, false} {
		for spec.Pause() != want {
			select {
			case <-ctx.Done():
				return RunResult{}, ErrCancelled
			case <-time.After(time.Millisecond):
			}
		}
		u := Update{State: StateTraining, Detail: "Training", Progress: Progress{Iter: 5, Iters: 10, Paused: want}}
		if want {
			u.Detail = PausedDetail
		}
		update(u)
	}
	return p.fakeTrainer.Run(ctx, spec, update)
}

// A run pauses while Toskar steps aside. The job says so at once, and the
// computer no longer promises how long training has left (#1705).
func TestTrainingPausesWhileSteppingAside(t *testing.T) {
	h := newHarness(t, "ok")
	ctx := context.Background()
	gate := share.New(time.Millisecond)
	h.svc.d.Admit = func(ctx context.Context, name string, waiting func(string)) (Hold, error) {
		return gate.Enter(ctx, share.Training, name, waiting)
	}
	aside := make(chan bool, 1)
	aside <- true
	h.svc.d.StepAside = func() bool {
		v := <-aside
		aside <- v
		return v
	}
	h.svc.d.Trainers = []Trainer{&pausingTrainer{fakeTrainer{mode: "ok"}}}
	ai, _ := h.svc.CreateAI(ctx, CreateInput{Name: "Tire Bot", BaseModelID: "small-q4"})
	if _, err := h.svc.AddMaterial(ctx, ai.ID, MaterialInput{Filename: "c.jsonl", Text: tireExamples(12)}); err != nil {
		t.Fatal(err)
	}
	job, err := h.svc.StartTraining(ctx, ai.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		j, _ := h.svc.Job(ctx, job.ID)
		if j.Progress.Paused {
			if j.Progress.Detail != PausedDetail || j.State != StateTraining || !h.svc.Paused() {
				t.Fatalf("paused job = %+v, service paused %v", j, h.svc.Paused())
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the job doesn't say it paused: %+v", j)
		}
		time.Sleep(time.Millisecond)
	}
	if w, ok := gate.Running(share.Training); !ok {
		t.Fatal("a paused run let go of the computer")
	} else if left, known := w.Remaining(); known {
		t.Fatalf("a paused run has %v left", left)
	}
	<-aside
	aside <- false
	if job = waitJob(t, h, job.ID); job.State != StateComplete || job.Progress.Paused || h.svc.Paused() {
		t.Fatalf("after the game: %+v, service paused %v", job, h.svc.Paused())
	}
}
