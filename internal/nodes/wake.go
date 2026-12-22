package nodes

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/yeixio/toskar-core/internal/wake"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// WakeInfo is what a paired computer said while it was awake, for when it
// sleeps (#1362).
type WakeInfo struct {
	Cards  []wake.Card       `json:"cards,omitempty"`
	Models []contracts.Model `json:"models,omitempty"`
}

// maxWakeCards bounds what a paired computer can have packets sent to.
const maxWakeCards = 4

// RememberWake keeps what a paired computer said.
func (m *Manager) RememberWake(ctx context.Context, nodeID string, info WakeInfo) error {
	var cards []wake.Card
	for _, c := range info.Cards {
		if _, err := wake.Packet(c.MAC); err == nil && len(cards) < maxWakeCards {
			cards = append(cards, c)
		}
	}
	info.Cards = cards
	raw, err := json.Marshal(info)
	if err != nil {
		return err
	}
	_, err = m.db.ExecContext(ctx, `UPDATE nodes SET wake_json = ? WHERE id = ? AND is_local = 0`, string(raw), nodeID)
	return err
}

// SetWake sets whether a paired computer is woken when it's needed.
func (m *Manager) SetWake(ctx context.Context, nodeID string, on bool) error {
	res, err := m.db.ExecContext(ctx, `
		UPDATE nodes SET wake_enabled = ? WHERE is_local = 0 AND id =
			(SELECT node_id FROM node_trust WHERE node_id = ? AND revoked_at IS NULL)`, on, nodeID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return contracts.NewError("NODE_NOT_FOUND", nil, fmt.Errorf("no paired computer has the ID %q", nodeID))
	}
	return nil
}

// WakeInfo is what a paired computer last said, empty when it never did.
func (m *Manager) WakeInfo(ctx context.Context, nodeID string) (WakeInfo, error) {
	var raw sql.NullString
	if err := m.db.QueryRowContext(ctx, `SELECT wake_json FROM nodes WHERE id = ?`, nodeID).Scan(&raw); err != nil {
		return WakeInfo{}, err
	}
	return parseWake(raw.String), nil
}

func parseWake(raw string) WakeInfo {
	var info WakeInfo
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &info)
	}
	return info
}

// wakeView is what Computers shows: never the cards' addresses.
func wakeView(enabled bool, info WakeInfo) *contracts.NodeWake {
	v := &contracts.NodeWake{Enabled: enabled, Known: len(info.Cards) > 0}
	for _, c := range info.Cards {
		v.Wired = v.Wired || c.Wired
		if c.Ready == "on" || v.Ready == "" {
			v.Ready = c.Ready
		}
	}
	return v
}

// Wake is a paired computer's network cards, by which it can be woken. An
// older Toskar doesn't answer.
func (c *Client) Wake(ctx context.Context) ([]wake.Card, error) {
	var out []wake.Card
	err := c.getJSON(ctx, "/internal/v1/wake", &out, true)
	return out, err
}

func (s *InternalServer) handleWake(w http.ResponseWriter, _ *http.Request) {
	cards := []wake.Card{}
	if s.deps.WakeCards != nil {
		cards = append(cards, s.deps.WakeCards()...)
	}
	writeJSON(w, cards)
}
