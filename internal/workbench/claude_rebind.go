package workbench

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

type claudeRebindHistory struct {
	GuestID  string   `json:"guest_id"`
	Subjects []string `json:"subjects"`
}

// The preview is never saved. Identity ties the confirmation to both sides of
// the change and to the exact profile, even if two windows are open.
type claudeReplacement struct {
	ID           string `json:"id"`
	Identity     string `json:"identity"`
	Email        string `json:"email"`
	Organization string `json:"organization"`
	Plan         string `json:"plan,omitempty"`
}

var errRebindChanged = errors.New("账号状态已变化，请重试")
var errRebindDuplicate = errors.New("此账号已绑定其他卡片，请在原卡片重新授权。")

func (list claudeAccountList) replacement(a *claudeAccount, reading claudeGuestSnapshot) (*claudeReplacement, error) {
	old, next := a.subject(), reading.subject()
	if a.Source != "managed" || a.Status != "changed" || old == "" || next == "" || old == next || a.Organization != "" && strings.TrimSpace(reading.Organization) == "" {
		return nil, errRebindChanged
	}
	if list.bySubject(next) != nil {
		return nil, errRebindDuplicate
	}
	token := sha256.Sum256([]byte(strings.Join([]string{a.ID, a.guestID(), old, next}, "\n")))
	return &claudeReplacement{a.ID, fmt.Sprintf("%x", token), reading.email(), strings.TrimSpace(reading.Organization), reading.Plan}, nil
}

func (s *Server) rebindClaudeAccount(parent context.Context, input claudeAccountInput) (*claudeReplacement, error) {
	epoch, ok := s.account.access()
	if !ok {
		return nil, errClaudeAccessLost
	}
	ctx, cancel := context.WithTimeout(parent, claudeAccountProbeTimeout)
	stop := context.AfterFunc(epoch, cancel)
	defer func() { stop(); cancel() }()
	first, err := s.accountForRoute(input.ID)
	if err != nil || first.Source != "managed" || first.Status != "changed" || first.subject() == "" {
		return nil, errRebindChanged
	}
	// Do not hold either admission lock while waiting for the official CLI.
	reading, err := s.probeClaude(ctx, first.guestID())
	if err != nil {
		return nil, &accountProbeError{cause: err}
	}
	list, err := s.lockAccountRoute(ctx, input.ID, false)
	if err != nil {
		return nil, err
	}
	defer s.op.Unlock()
	m := &s.claudeAccounts
	defer m.mu.Unlock()
	a := list.find(input.ID)
	if a == nil || a.guestID() != first.guestID() || a.subject() != first.subject() || m.refreshing[input.ID] != nil {
		return nil, errRebindChanged
	}
	preview, err := list.replacement(a, reading)
	if err != nil || input.Action == "preview_rebind" {
		return preview, err
	}
	if preview.Identity != input.Identity {
		return nil, errRebindChanged
	}
	selection := claudeSelection{ID: a.ID, GuestID: a.guestID()}
	if err := s.checkCLIAccountUse(selection, true); err != nil {
		return nil, err
	}
	if login, err := s.terminals.existingProfileLogin(selection, true); login != nil || err != nil || s.activeAccountRuns()[a.ID] > 0 {
		return nil, errors.New("请先结束此账号的登录或运行中的终端，再更改登录身份")
	}
	// Recheck inside the directory while admission is locked. Private service
	// authorizations stay outside the new login, even on a repeated attempt.
	expected := reading.subject()
	if m.rebindLogin != nil {
		reading, err = m.rebindLogin(ctx, a.guestID(), expected)
	} else {
		reading, err = s.readClaudeGuestReport(ctx, a.guestID(), "exec /usr/local/libexec/claude-account rebind-login "+a.guestID()+" "+expected)
	}
	if err != nil {
		return nil, err
	}
	if reading.subject() != expected {
		return nil, errRebindChanged
	}
	if a.Rebind == nil || a.Rebind.GuestID != a.guestID() {
		a.Rebind = &claudeRebindHistory{GuestID: a.guestID()}
	}
	if !slices.Contains(a.Rebind.Subjects, a.subject()) {
		a.Rebind.Subjects = append(a.Rebind.Subjects, a.subject())
	}
	if strings.EqualFold(a.Label, a.Email) {
		a.Label = preview.Email
	}
	a.Email, a.Organization, a.CodeUnlinked = preview.Email, preview.Organization, false
	a.Quota, a.UsageStatus, a.UsageCheckedAt = nil, "", 0
	if a.DesktopStatus == "ready" {
		a.DesktopStatus = "identity_conflict"
	}
	if err := list.observe(a.ID, reading, time.Now()); err != nil {
		return nil, err
	}
	list.undismissDefault(reading.subject())
	if ctx.Err() != nil || epoch.Err() != nil {
		return nil, errClaudeAccessLost
	}
	if err := s.saveClaudeAccounts(list); err != nil {
		return nil, err
	}
	if m.loginAccount == a.ID || m.loginAccount == "" {
		m.loginNotice = ""
	}
	if m.replacement != nil && m.replacement.ID == a.ID {
		m.replacement = nil
	}
	return preview, nil
}

// Map only saved conversations covered by a confirmed in-place change.
// A launch in flight, another directory or an ordinary login drift must never
// gain this permission. The official CLI still checks the new subject at launch.
func (list claudeAccountList) resumeSelection(saved claudeSelection) claudeSelection {
	a := list.find(saved.ID)
	if a == nil || a.Rebind == nil || a.Source != "managed" || a.guestID() != saved.GuestID || a.Rebind.GuestID != saved.GuestID {
		return saved
	}
	if a.Status == "ready" && !a.CodeUnlinked && validClaudeSubject(saved.Subject) && slices.Contains(a.Rebind.Subjects, saved.Subject) {
		saved.Subject = a.subject()
	}
	return saved
}
