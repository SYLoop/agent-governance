package console

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"

	"github.com/yansigit/agent-governance/console/access"
	"github.com/yansigit/agent-governance/console/accounts"
	"github.com/yansigit/agent-governance/contracts/rbac"
)

const sessionCookie = "ag_session"

type session struct {
	ID        string
	AccountID string
	TenantID  string
	Email     string
	Role      string
	CSRF      string
	Expires   time.Time
}

func (s session) allows(p access.Permission) bool {
	role, ok := rbac.Parse(s.Role)
	if !ok {
		return false
	}
	return access.Allows(role, p)
}

type sessionStore struct {
	mu    sync.Mutex
	ttl   time.Duration
	items map[string]session
}

func newSessionStore() *sessionStore {
	return &sessionStore{ttl: 12 * time.Hour, items: map[string]session{}}
}

func (s *sessionStore) create(acc accounts.Account, now time.Time) (session, error) {
	id, err := randomHex(32)
	if err != nil {
		return session{}, err
	}
	csrf, err := randomHex(32)
	if err != nil {
		return session{}, err
	}
	sess := session{
		ID: id, AccountID: acc.ID, TenantID: acc.TenantID, Email: acc.Email,
		Role: acc.Role, CSRF: csrf, Expires: now.Add(s.ttl),
	}
	s.mu.Lock()
	s.items[id] = sess
	s.mu.Unlock()
	return sess, nil
}

func (s *sessionStore) get(id string, now time.Time) (session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.items[id]
	if !ok || !now.Before(sess.Expires) {
		delete(s.items, id)
		return session{}, false
	}
	return sess, true
}

func (s *sessionStore) delete(id string) {
	s.mu.Lock()
	delete(s.items, id)
	s.mu.Unlock()
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
