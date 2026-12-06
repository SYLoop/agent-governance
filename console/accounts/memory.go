package accounts

import (
	"context"
	"strings"
	"sync"

	"github.com/yansigit/agent-governance/contracts/rbac"
	"golang.org/x/crypto/bcrypt"
)

// HashCost is the bcrypt cost. Tests set this to bcrypt.MinCost.
var HashCost = bcrypt.DefaultCost

// Memory is an in-memory account store. Email is unique across tenants.
type Memory struct {
	mu      sync.Mutex
	byID    map[string]record
	byEmail map[string]string
}

type record struct {
	Account
	hash []byte
}

// NewMemory returns an empty account store.
func NewMemory() *Memory {
	return &Memory{byID: map[string]record{}, byEmail: map[string]string{}}
}

// Create stores a local account. The email is stored lowercase.
func (m *Memory) Create(ctx context.Context, tenantID, email, role, password, idpSubject string) (Account, error) {
	_ = ctx
	acc, hash, err := newAccount(tenantID, email, role, password, idpSubject)
	if err != nil {
		return Account{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.byEmail[acc.Email]; ok {
		return Account{}, ErrConflict
	}
	m.byEmail[acc.Email] = acc.ID
	m.byID[acc.ID] = record{Account: acc, hash: hash}
	return acc, nil
}

// Authenticate checks email and password.
// An unknown email and a wrong password return the same error.
func (m *Memory) Authenticate(ctx context.Context, email, password string) (Account, error) {
	_ = ctx
	email = normalizeEmail(email)
	m.mu.Lock()
	id := m.byEmail[email]
	rec, ok := m.byID[id]
	m.mu.Unlock()
	if !ok {
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		return Account{}, ErrUnauthorized
	}
	if bcrypt.CompareHashAndPassword(rec.hash, []byte(password)) != nil {
		return Account{}, ErrUnauthorized
	}
	return rec.Account, nil
}

func newAccount(tenantID, email, role, password, idpSubject string) (Account, []byte, error) {
	tenantID = strings.TrimSpace(tenantID)
	email = normalizeEmail(email)
	role = strings.TrimSpace(role)
	idpSubject = strings.TrimSpace(idpSubject)
	if tenantID == "" || len(tenantID) > 80 {
		return Account{}, nil, ErrInvalid
	}
	if !strings.Contains(email, "@") || len(email) > 320 {
		return Account{}, nil, ErrInvalid
	}
	parsed, ok := rbac.Parse(role)
	if !ok {
		return Account{}, nil, ErrInvalid
	}
	if len(password) < 8 || len(password) > 72 {
		return Account{}, nil, ErrInvalid
	}
	if len(idpSubject) > 200 {
		return Account{}, nil, ErrInvalid
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), HashCost)
	if err != nil {
		return Account{}, nil, err
	}
	return Account{
		ID:         newID(),
		TenantID:   tenantID,
		Email:      email,
		Role:       string(parsed),
		IDPSubject: idpSubject,
	}, hash, nil
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}
