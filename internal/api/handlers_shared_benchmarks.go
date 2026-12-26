package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/yeixio/toskar-core/internal/ratings"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// sharedBenchmarkRoutes share what a benchmark measured with the community
// (#964, contract 1.194). Admins only, as benchmarks are. They come before
// /benchmarks/{id}, which would take "shared" for an ID.
func (s *Server) sharedBenchmarkRoutes(api *mux.Router) {
	api.HandleFunc("/benchmarks/shared", s.ratingsHandler(s.handleSharedBenchmarks)).Methods(http.MethodGet)
	api.HandleFunc("/benchmarks/shared/{model}", s.ratingsHandler(s.handleWithdrawBenchmarks)).Methods(http.MethodDelete)
	api.HandleFunc("/benchmarks/{id}/share", s.ratingsHandler(s.handleBenchmarkShares)).Methods(http.MethodGet)
	api.HandleFunc("/benchmarks/{id}/share", s.ratingsHandler(s.handleShareBenchmark)).Methods(http.MethodPost)
}

func writeBenchmarkShareErr(w http.ResponseWriter, err error) {
	var se *ratings.BenchmarkShareError
	switch {
	case errors.As(err, &se):
		writeErr(w, http.StatusBadGateway, "BENCHMARK_SHARE_UNREACHABLE", err.Error(), nil)
	case errors.Is(err, ratings.ErrBenchmarkUnsupported):
		writeErr(w, http.StatusBadGateway, "BENCHMARK_SHARE_UNSUPPORTED", err.Error(), nil)
	case errors.Is(err, ratings.ErrBenchmarkNotDone):
		writeErr(w, http.StatusConflict, "BENCHMARK_NOT_DONE", err.Error(), nil)
	case errors.Is(err, ratings.ErrBenchmarkNotShareable):
		writeErr(w, http.StatusUnprocessableEntity, "BENCHMARK_NOT_SHAREABLE", err.Error(), nil)
	case errors.Is(err, ratings.ErrBenchmarkNotShared):
		writeErr(w, http.StatusNotFound, "BENCHMARK_NOT_SHARED", err.Error(), nil)
	default:
		writeErrFrom(w, http.StatusInternalServerError, "BENCHMARK_SHARE_FAILED", err)
	}
}

// benchmarkJob is the benchmark a request names, or a 404.
func (s *Server) benchmarkJob(w http.ResponseWriter, r *http.Request) (*contracts.BenchmarkJob, bool) {
	if s.deps.GetBenchmark != nil {
		if job, err := s.deps.GetBenchmark(r.Context(), mux.Vars(r)["id"]); err == nil && job != nil {
			return job, true
		}
	}
	writeErr(w, http.StatusNotFound, "NOT_FOUND", "Benchmark not found.", nil)
	return nil, false
}

func (s *Server) handleBenchmarkShares(w http.ResponseWriter, r *http.Request) {
	job, ok := s.benchmarkJob(w, r)
	if !ok {
		return
	}
	list, err := s.ratings.BenchmarkShares(r.Context(), *job)
	if err != nil {
		writeBenchmarkShareErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleShareBenchmark(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ModelIDs []string `json:"model_ids"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, "INVALID_BODY", "The body must be JSON with model_ids.", nil)
		return
	}
	job, ok := s.benchmarkJob(w, r)
	if !ok {
		return
	}
	list, err := s.ratings.ShareBenchmark(r.Context(), *job, in.ModelIDs)
	if err != nil {
		writeBenchmarkShareErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleSharedBenchmarks(w http.ResponseWriter, r *http.Request) {
	list, err := s.ratings.SharedBenchmarks(r.Context())
	if err != nil {
		writeBenchmarkShareErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleWithdrawBenchmarks(w http.ResponseWriter, r *http.Request) {
	if err := s.ratings.WithdrawBenchmarks(r.Context(), mux.Vars(r)["model"]); err != nil {
		writeBenchmarkShareErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
