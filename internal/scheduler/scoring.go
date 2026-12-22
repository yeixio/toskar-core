package scheduler

import (
	"slices"
	"strings"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

// ScoreInput drives deterministic node scoring.
type ScoreInput struct {
	Role          string
	ModelID       string
	Profile       contracts.AIProfile
	Nodes         []NodeCandidate
	RunningModels map[string]map[string]struct{} // nodeID -> modelIDs
	ActiveTasks   map[string]int                 // nodeID -> count
	// AvoidNodeIDs softly prefers placing this role on a different computer
	// than earlier roles in the same Team turn (automatic spread).
	AvoidNodeIDs []string
	// ExcludeNodeIDs are never chosen, such as a computer where the model
	// just failed.
	ExcludeNodeIDs []string
	// RequireModel skips computers that do not have the model.
	RequireModel bool
	// Training are the computers training an AI now, by node ID. Work goes
	// to another computer that has the model when there is one (#111).
	Training map[string]bool
	// Aside are the computers whose graphics card another program, such as
	// a game, is using, by node ID (#1363). Work goes to another computer
	// that has the model when there is one, unless the model is kept
	// running there, which stays on the card.
	Aside map[string]bool
	// Asleep are the computers that would first have to be woken, by node
	// ID (#1362): one that's awake and has the model answers when there is
	// one.
	Asleep map[string]bool
	// KeptRunning are the computers keeping the model loaded, by node ID
	// (#966): it's ready there, so its requests go there.
	KeptRunning map[string]bool
	// NoRoom are the computers whose always-running models leave too little
	// memory for this model (#966). Another computer with the model answers
	// when there is one; none is unloaded to make room.
	NoRoom map[string]bool

	// Speeds, when set, predicts each computer's time to answer from what
	// it measured before (#836). PromptTokens is the request's estimated
	// size, InFlightTokens the prompt tokens each computer is working on
	// now, and Previous where the chat's last turn ran.
	Speeds         *Speeds
	PromptTokens   int
	InFlightTokens map[string]int // nodeID -> tokens
	Previous       *PreviousTurn
}

// PreviousTurn is where a chat's last turn ran: that computer has the chat
// in its prompt cache, about Tokens of it, while it runs ModelID.
type PreviousTurn struct {
	NodeID  string
	ModelID string
	Tokens  int
}

// trainingPenalty sends work away from a computer that is training: an idle
// computer with the model wins even over a training one that has it
// running, yet a training computer that is the only one with the model
// stays above Place's floor and still answers.
const trainingPenalty = 250

// noRoomPenalty sends work away from a computer whose always-running models
// hold the memory, as trainingPenalty does, so the only computer with the
// model still answers, or says why it can't.
const noRoomPenalty = 250

// asidePenalty sends work away from a computer that stepped aside for a
// game, as trainingPenalty does. The only computer with the model still
// answers, on its processor.
const asidePenalty = 250

// asleepPenalty leaves a sleeping computer asleep while another one has the
// model. The only one with it is woken.
const asleepPenalty = 250

// baseRole strips a worker slot's number, so "worker:2" follows the
// worker role's pin.
func baseRole(role string) string {
	if i := strings.IndexByte(role, ':'); i > 0 {
		return role[:i]
	}
	return role
}

// NodeCandidate is a schedulable node snapshot.
type NodeCandidate struct {
	Node            contracts.Node
	InstalledModels map[string]struct{}
	FreeMemory      uint64
}

// ScoredNode includes placement score and reason fragments.
type ScoredNode struct {
	NodeID  string
	Score   int
	Reasons []string
}

// Score ranks nodes for a role placement.
func Score(input ScoreInput) []ScoredNode {
	var out []ScoredNode
	for _, n := range input.Nodes {
		s := ScoredNode{NodeID: n.Node.ID}
		if !n.Node.Paired && !n.Node.IsLocal {
			continue
		}
		if n.Node.Status != contracts.NodeStatusOnline && n.Node.Status != "" {
			s.Reasons = append(s.Reasons, "offline")
			continue
		}
		policy := input.Profile.NodePolicy
		// The profile's execution rules (§20): denied computers, and this
		// computer only, are never used.
		if slices.Contains(policy.DeniedNodes, n.Node.ID) || slices.Contains(input.ExcludeNodeIDs, n.Node.ID) {
			continue
		}
		if policy.Remote == "off" && !n.Node.IsLocal {
			continue
		}
		if _, ok := n.InstalledModels[input.ModelID]; input.RequireModel && input.ModelID != "" && !ok {
			continue
		}
		if slices.Contains(policy.PreferredNodes, n.Node.ID) {
			s.Score += 120
			s.Reasons = append(s.Reasons, "preferred computer")
		}

		// Explicit pin.
		for _, r := range input.Profile.Roles {
			if r.Role == baseRole(input.Role) && r.NodeID != "" {
				if r.NodeID == n.Node.ID {
					s.Score += 1000
					s.Reasons = append(s.Reasons, "explicitly pinned")
				} else {
					s.Score -= 1000
					s.Reasons = append(s.Reasons, "pinned elsewhere")
				}
			}
		}

		if _, ok := n.InstalledModels[input.ModelID]; ok {
			s.Score += 200
			s.Reasons = append(s.Reasons, "model installed")
		} else if input.ModelID != "" {
			s.Score -= 500
			s.Reasons = append(s.Reasons, "model not installed")
		}

		if running := input.RunningModels[n.Node.ID]; running != nil {
			if _, ok := running[input.ModelID]; ok {
				s.Score += 150
				s.Reasons = append(s.Reasons, "model already running")
			}
		}
		if _, ok := input.RunningModels[n.Node.ID][input.ModelID]; !ok && input.KeptRunning[n.Node.ID] {
			s.Score += 150
			s.Reasons = append(s.Reasons, "model kept running there")
		}

		if n.FreeMemory > 0 {
			s.Score += 50
			s.Reasons = append(s.Reasons, "has free memory")
		}

		if n.Node.IsLocal {
			if input.Profile.NodePolicy.Mode == "prefer_local" {
				s.Score += 100
				s.Reasons = append(s.Reasons, "prefer_local policy")
			} else {
				// Tiny tie-break only — easy mode should happily use remotes.
				s.Score += 5
				s.Reasons = append(s.Reasons, "local node tie-breaker")
			}
		}

		for _, avoid := range input.AvoidNodeIDs {
			if avoid != "" && avoid == n.Node.ID && !input.Asleep[avoid] {
				// Only soft-spread under automatic policy; prefer_local keeps work here.
				if input.Profile.NodePolicy.Mode != "prefer_local" {
					s.Score -= 180
					s.Reasons = append(s.Reasons, "spread across computers")
				}
				break
			}
		}

		if input.Training[n.Node.ID] && input.Profile.NodePolicy.Mode != "prefer_local" {
			s.Score -= trainingPenalty
			s.Reasons = append(s.Reasons, "training on this computer")
		}

		if input.Aside[n.Node.ID] && !input.KeptRunning[n.Node.ID] && input.Profile.NodePolicy.Mode != "prefer_local" {
			s.Score -= asidePenalty
			s.Reasons = append(s.Reasons, "another program is using the graphics card")
		}

		if input.Asleep[n.Node.ID] {
			s.Score -= asleepPenalty
			s.Reasons = append(s.Reasons, "asleep")
		}

		if input.NoRoom[n.Node.ID] && input.Profile.NodePolicy.Mode != "prefer_local" {
			s.Score -= noRoomPenalty
			s.Reasons = append(s.Reasons, "always-running models hold the memory")
		}

		taskCount := input.ActiveTasks[n.Node.ID]
		s.Score -= taskCount * 10
		if taskCount > 0 {
			s.Reasons = append(s.Reasons, "lower task load preferred")
		}

		out = append(out, s)
	}
	predict(input, out)
	return out
}
