package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	policyc "github.com/yansigit/agent-governance/contracts/policy"
	"github.com/yansigit/agent-governance/services/policy"
)

// PolicyRecord is the logical policy. Versions are immutable rows.
type PolicyRecord struct {
	ID            string    `json:"id"`
	TenantID      string    `json:"tenant_id"`
	Name          string    `json:"name"`
	CreatedBy     string    `json:"created_by"`
	CreatedAt     time.Time `json:"created_at"`
	LatestVersion int       `json:"latest_version"`
}

// VersionRecord is one stored policy version.
type VersionRecord struct {
	ID        string          `json:"id"`
	PolicyID  string          `json:"policy_id"`
	Version   int             `json:"version"`
	Document  policy.Document `json:"document"`
	CreatedBy string          `json:"created_by"`
	CreatedAt time.Time       `json:"created_at"`
}

// Assignment binds a policy version to a scope.
type Assignment struct {
	ID        string    `json:"id"`
	TenantID  string    `json:"tenant_id"`
	PolicyID  string    `json:"policy_id"`
	Version   int       `json:"version"`
	Scope     string    `json:"scope"`
	ScopeID   string    `json:"scope_id"`
	CreatedAt time.Time `json:"created_at"`
}

// Propagation is the push/ack tally for the tenant.
type Propagation struct {
	Pushed  int `json:"pushed"`
	Acked   int `json:"acked"`
	Pending int `json:"pending"`
}

// StoredDecision is an evaluation pinned to the policy version that produced it.
type StoredDecision struct {
	policy.Decision
	PolicyID string `json:"policy_id"`
	Version  int    `json:"version"`
}

// CreatePolicy stores version 1 of a new policy.
func (db *DB) CreatePolicy(ctx context.Context, tenantID, actor, name string, doc policy.Document, at time.Time) (PolicyRecord, VersionRecord, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 200 {
		return PolicyRecord{}, VersionRecord{}, fmt.Errorf("%w: name", ErrInvalid)
	}
	if err := policy.Validate(doc); err != nil {
		return PolicyRecord{}, VersionRecord{}, fmt.Errorf("%w: document", ErrInvalid)
	}
	var err error
	actor, err = cleanActor(actor)
	if err != nil {
		return PolicyRecord{}, VersionRecord{}, err
	}
	raw, err := marshalDocument(doc)
	if err != nil {
		return PolicyRecord{}, VersionRecord{}, err
	}
	policyID := newUUID()
	versionID := newUUID()
	at = at.UTC()
	rec := PolicyRecord{ID: policyID, TenantID: tenantID, Name: name, CreatedBy: actor, CreatedAt: at, LatestVersion: 1}
	ver := VersionRecord{ID: versionID, PolicyID: policyID, Version: 1, Document: doc, CreatedBy: actor, CreatedAt: at}
	err = db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO policies (id, tenant_id, name, created_by, created_at)
			VALUES ($1, $2, $3, $4, $5)`, policyID, tenantID, name, actor, at)
		if err != nil {
			return mapErr(err)
		}
		if err := insertVersion(ctx, tx, tenantID, versionID, policyID, 1, raw, actor, at); err != nil {
			return err
		}
		return appendAudit(ctx, tx, tenantID, actor, "policy.create", policyID, map[string]any{
			"name": name, "version": 1,
		}, at)
	})
	if err != nil {
		return PolicyRecord{}, VersionRecord{}, err
	}
	return rec, ver, nil
}

// AddPolicyVersion appends the next immutable version.
func (db *DB) AddPolicyVersion(ctx context.Context, tenantID, actor, policyID string, doc policy.Document, at time.Time) (VersionRecord, error) {
	if err := checkUUID(policyID); err != nil {
		return VersionRecord{}, err
	}
	if err := policy.Validate(doc); err != nil {
		return VersionRecord{}, fmt.Errorf("%w: document", ErrInvalid)
	}
	var err error
	actor, err = cleanActor(actor)
	if err != nil {
		return VersionRecord{}, err
	}
	raw, err := marshalDocument(doc)
	if err != nil {
		return VersionRecord{}, err
	}
	at = at.UTC()
	var ver VersionRecord
	err = db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		var latest int
		err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(version), 0) FROM policy_versions WHERE policy_id = $1`, policyID).Scan(&latest)
		if err != nil {
			return err
		}
		if latest == 0 {
			return ErrNotFound
		}
		next := latest + 1
		id := newUUID()
		if err := insertVersion(ctx, tx, tenantID, id, policyID, next, raw, actor, at); err != nil {
			return err
		}
		ver = VersionRecord{ID: id, PolicyID: policyID, Version: next, Document: doc, CreatedBy: actor, CreatedAt: at}
		return appendAudit(ctx, tx, tenantID, actor, "policy.version", policyID, map[string]any{
			"version": next,
		}, at)
	})
	if err != nil {
		return VersionRecord{}, err
	}
	return ver, nil
}

// GetPolicyVersion loads one version. version 0 is the latest.
func (db *DB) GetPolicyVersion(ctx context.Context, tenantID, policyID string, version int) (VersionRecord, error) {
	if err := checkUUID(policyID); err != nil {
		return VersionRecord{}, err
	}
	var ver VersionRecord
	err := db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		var err error
		ver, err = loadVersion(ctx, tx, policyID, version)
		return err
	})
	return ver, err
}

// Evaluate runs the stored document. version 0 uses the latest version.
func (db *DB) Evaluate(ctx context.Context, tenantID, policyID string, version int, action policy.Action) (StoredDecision, error) {
	ver, err := db.GetPolicyVersion(ctx, tenantID, policyID, version)
	if err != nil {
		return StoredDecision{}, err
	}
	decision, err := policy.EvaluateContext(ctx, ver.Document, action)
	if err != nil {
		return StoredDecision{}, fmt.Errorf("%w: document", ErrInvalid)
	}
	return StoredDecision{Decision: decision, PolicyID: policyID, Version: ver.Version}, nil
}

// Assign binds a policy version to a scope. Repeating the same scope updates the version.
func (db *DB) Assign(ctx context.Context, tenantID, actor, policyID string, version int, scope, scopeID string, at time.Time) (Assignment, error) {
	if err := checkUUID(policyID); err != nil {
		return Assignment{}, err
	}
	scope = strings.TrimSpace(scope)
	scopeID = strings.TrimSpace(scopeID)
	if version < 1 || scopeID == "" {
		return Assignment{}, fmt.Errorf("%w: assignment", ErrInvalid)
	}
	switch scope {
	case "tenant", "user", "team", "endpoint":
	default:
		return Assignment{}, fmt.Errorf("%w: scope", ErrInvalid)
	}
	var err error
	actor, err = cleanActor(actor)
	if err != nil {
		return Assignment{}, err
	}
	at = at.UTC()
	var asg Assignment
	err = db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		if _, err := loadVersion(ctx, tx, policyID, version); err != nil {
			return err
		}
		if err := checkScope(ctx, tx, tenantID, scope, scopeID); err != nil {
			return err
		}
		id := newUUID()
		err := tx.QueryRow(ctx, `
			INSERT INTO policy_assignments (
				id, tenant_id, policy_id, version, scope, scope_id, created_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (tenant_id, policy_id, scope, scope_id) DO UPDATE
			SET version = EXCLUDED.version, created_at = EXCLUDED.created_at
			RETURNING id::text, tenant_id::text, policy_id::text, version, scope, scope_id, created_at`,
			id, tenantID, policyID, version, scope, scopeID, at).Scan(
			&asg.ID, &asg.TenantID, &asg.PolicyID, &asg.Version, &asg.Scope, &asg.ScopeID, &asg.CreatedAt)
		if err != nil {
			return mapErr(err)
		}
		return appendAudit(ctx, tx, tenantID, actor, "policy.assign", asg.ID, map[string]any{
			"policy_id": policyID, "version": version, "scope": scope, "scope_id": scopeID,
		}, at)
	})
	if err != nil {
		return Assignment{}, err
	}
	return asg, nil
}

// Push writes one receipt per endpoint in the assignment scope.
// Receipts that already exist for that version are not returned again.
func (db *DB) Push(ctx context.Context, tenantID, actor, assignmentID string, at time.Time) (policyc.PushResult, error) {
	if err := checkUUID(assignmentID); err != nil {
		return policyc.PushResult{}, err
	}
	var err error
	actor, err = cleanActor(actor)
	if err != nil {
		return policyc.PushResult{}, err
	}
	at = at.UTC()
	var result policyc.PushResult
	err = db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		asg, err := loadAssignment(ctx, tx, assignmentID)
		if err != nil {
			return err
		}
		ids, err := pushTargets(ctx, tx, asg)
		if err != nil {
			return err
		}
		for _, endpointID := range ids {
			var receiptID string
			var pushed time.Time
			err := tx.QueryRow(ctx, `
				INSERT INTO policy_pushes (
					id, tenant_id, assignment_id, endpoint_id, version, pushed_at
				) VALUES ($1, $2, $3, $4, $5, $6)
				ON CONFLICT (assignment_id, endpoint_id, version) DO NOTHING
				RETURNING id::text, pushed_at`,
				newUUID(), tenantID, asg.ID, endpointID, asg.Version, at).Scan(&receiptID, &pushed)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return mapErr(err)
			}
			result.Receipts = append(result.Receipts, policyc.Receipt{
				ID: receiptID, AssignmentID: asg.ID, EndpointID: endpointID,
				Version: asg.Version, PushedAt: pushed,
			})
		}
		if result.Receipts == nil {
			result.Receipts = []policyc.Receipt{}
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM policy_pushes WHERE acked_at IS NULL`).Scan(&result.Pending); err != nil {
			return err
		}
		return appendAudit(ctx, tx, tenantID, actor, "policy.push", assignmentID, map[string]any{
			"version": asg.Version, "new_receipts": len(result.Receipts),
		}, at)
	})
	if err != nil {
		return policyc.PushResult{}, err
	}
	return result, nil
}

// Ack marks one receipt applied. A second ack returns First false and the original time.
func (db *DB) Ack(ctx context.Context, tenantID, actor, pushID string, at time.Time) (policyc.AckResult, error) {
	if err := checkUUID(pushID); err != nil {
		return policyc.AckResult{}, err
	}
	var err error
	actor, err = cleanActor(actor)
	if err != nil {
		return policyc.AckResult{}, err
	}
	at = at.UTC()
	var result policyc.AckResult
	err = db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		var pushed time.Time
		err := tx.QueryRow(ctx, `
			UPDATE policy_pushes SET acked_at = $2
			WHERE id = $1 AND acked_at IS NULL
			RETURNING id::text, endpoint_id::text, version, pushed_at`, pushID, at).Scan(
			&result.PushID, &result.EndpointID, &result.Version, &pushed)
		if err == nil {
			result.PushedAt = pushed
			result.AckedAt = at
			result.First = true
			result.Seconds = at.Sub(pushed).Seconds()
			return appendAudit(ctx, tx, tenantID, actor, "policy.ack", pushID, map[string]any{
				"endpoint_id": result.EndpointID, "version": result.Version,
			}, at)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return mapErr(err)
		}
		var acked *time.Time
		err = tx.QueryRow(ctx, `
			SELECT id::text, endpoint_id::text, version, pushed_at, acked_at
			FROM policy_pushes WHERE id = $1`, pushID).Scan(
			&result.PushID, &result.EndpointID, &result.Version, &pushed, &acked)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if acked == nil {
			return ErrNotFound
		}
		result.PushedAt = pushed
		result.AckedAt = acked.UTC()
		result.First = false
		result.Seconds = result.AckedAt.Sub(pushed).Seconds()
		return nil
	})
	if err != nil {
		return policyc.AckResult{}, err
	}
	return result, nil
}

// Propagation counts receipts in the tenant.
func (db *DB) Propagation(ctx context.Context, tenantID string) (Propagation, error) {
	var p Propagation
	err := db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT count(*),
			       count(*) FILTER (WHERE acked_at IS NOT NULL),
			       count(*) FILTER (WHERE acked_at IS NULL)
			FROM policy_pushes`).Scan(&p.Pushed, &p.Acked, &p.Pending)
	})
	return p, err
}

// EffectiveAssignment picks the assignment that applies to an endpoint.
// Precedence is endpoint, then user, then team, then tenant.
func (db *DB) EffectiveAssignment(ctx context.Context, tenantID, endpointID string) (Assignment, error) {
	if err := checkUUID(endpointID); err != nil {
		return Assignment{}, err
	}
	var best Assignment
	found := false
	err := db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		var epID, userID, teamID string
		var userPtr *string
		err := tx.QueryRow(ctx, `SELECT id::text, user_id::text, team_id FROM endpoints WHERE id = $1`, endpointID).Scan(&epID, &userPtr, &teamID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if userPtr != nil {
			userID = *userPtr
		}
		rows, err := tx.Query(ctx, `
			SELECT id::text, tenant_id::text, policy_id::text, version, scope, scope_id, created_at
			FROM policy_assignments`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var asg Assignment
			if err := rows.Scan(&asg.ID, &asg.TenantID, &asg.PolicyID, &asg.Version, &asg.Scope, &asg.ScopeID, &asg.CreatedAt); err != nil {
				return err
			}
			if !assignmentMatches(asg, tenantID, epID, userID, teamID) {
				continue
			}
			if !found || betterAssignment(asg, best) {
				best = asg
				found = true
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if !found {
			return ErrNotFound
		}
		return nil
	})
	if err != nil {
		return Assignment{}, err
	}
	return best, nil
}

func insertVersion(ctx context.Context, tx pgx.Tx, tenantID, id, policyID string, version int, document, actor string, at time.Time) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO policy_versions (id, tenant_id, policy_id, version, document, created_by, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		id, tenantID, policyID, version, document, actor, at)
	return mapErr(err)
}

func loadVersion(ctx context.Context, tx pgx.Tx, policyID string, version int) (VersionRecord, error) {
	var ver VersionRecord
	var raw string
	var err error
	if version == 0 {
		err = tx.QueryRow(ctx, `
			SELECT id::text, policy_id::text, version, document, created_by, created_at
			FROM policy_versions WHERE policy_id = $1
			ORDER BY version DESC LIMIT 1`, policyID).Scan(
			&ver.ID, &ver.PolicyID, &ver.Version, &raw, &ver.CreatedBy, &ver.CreatedAt)
	} else {
		err = tx.QueryRow(ctx, `
			SELECT id::text, policy_id::text, version, document, created_by, created_at
			FROM policy_versions WHERE policy_id = $1 AND version = $2`, policyID, version).Scan(
			&ver.ID, &ver.PolicyID, &ver.Version, &raw, &ver.CreatedBy, &ver.CreatedAt)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return VersionRecord{}, ErrNotFound
	}
	if err != nil {
		return VersionRecord{}, err
	}
	if err := json.Unmarshal([]byte(raw), &ver.Document); err != nil {
		return VersionRecord{}, err
	}
	return ver, nil
}

func loadAssignment(ctx context.Context, tx pgx.Tx, id string) (Assignment, error) {
	var asg Assignment
	err := tx.QueryRow(ctx, `
		SELECT id::text, tenant_id::text, policy_id::text, version, scope, scope_id, created_at
		FROM policy_assignments WHERE id = $1`, id).Scan(
		&asg.ID, &asg.TenantID, &asg.PolicyID, &asg.Version, &asg.Scope, &asg.ScopeID, &asg.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Assignment{}, ErrNotFound
	}
	return asg, err
}

func pushTargets(ctx context.Context, tx pgx.Tx, asg Assignment) ([]string, error) {
	var (
		rows pgx.Rows
		err  error
	)
	switch asg.Scope {
	case "tenant":
		rows, err = tx.Query(ctx, `SELECT id::text FROM endpoints ORDER BY id`)
	case "endpoint":
		rows, err = tx.Query(ctx, `SELECT id::text FROM endpoints WHERE id = $1`, asg.ScopeID)
	case "user":
		rows, err = tx.Query(ctx, `SELECT id::text FROM endpoints WHERE user_id = $1 ORDER BY id`, asg.ScopeID)
	case "team":
		rows, err = tx.Query(ctx, `SELECT id::text FROM endpoints WHERE team_id = $1 ORDER BY id`, asg.ScopeID)
	default:
		return nil, fmt.Errorf("%w: scope", ErrInvalid)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func checkScope(ctx context.Context, tx pgx.Tx, tenantID, scope, scopeID string) error {
	switch scope {
	case "tenant":
		if scopeID != tenantID {
			return fmt.Errorf("%w: tenant scope", ErrInvalid)
		}
		return nil
	case "team":
		return nil
	case "user":
		if err := checkUUID(scopeID); err != nil {
			return err
		}
		var one int
		err := tx.QueryRow(ctx, `SELECT 1 FROM users WHERE id = $1`, scopeID).Scan(&one)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: user", ErrInvalid)
		}
		return err
	case "endpoint":
		if err := checkUUID(scopeID); err != nil {
			return err
		}
		var one int
		err := tx.QueryRow(ctx, `SELECT 1 FROM endpoints WHERE id = $1`, scopeID).Scan(&one)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: endpoint", ErrInvalid)
		}
		return err
	default:
		return fmt.Errorf("%w: scope", ErrInvalid)
	}
}

func assignmentMatches(asg Assignment, tenantID, endpointID, userID, teamID string) bool {
	switch asg.Scope {
	case "endpoint":
		return asg.ScopeID == endpointID
	case "user":
		return userID != "" && asg.ScopeID == userID
	case "team":
		return teamID != "" && asg.ScopeID == teamID
	case "tenant":
		return asg.ScopeID == tenantID
	default:
		return false
	}
}

func betterAssignment(next, cur Assignment) bool {
	if scopeRank(next.Scope) != scopeRank(cur.Scope) {
		return scopeRank(next.Scope) > scopeRank(cur.Scope)
	}
	if !next.CreatedAt.Equal(cur.CreatedAt) {
		return next.CreatedAt.After(cur.CreatedAt)
	}
	return next.Version > cur.Version
}

func scopeRank(scope string) int {
	switch scope {
	case "endpoint":
		return 4
	case "user":
		return 3
	case "team":
		return 2
	case "tenant":
		return 1
	default:
		return 0
	}
}

// ListPolicies returns the tenant's policies, oldest first.
func (db *DB) ListPolicies(ctx context.Context, tenantID string) ([]PolicyRecord, error) {
	var out []PolicyRecord
	err := db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT p.id::text, p.tenant_id::text, p.name, p.created_by, p.created_at,
			       COALESCE((SELECT MAX(v.version) FROM policy_versions v WHERE v.policy_id = p.id), 0)
			FROM policies p
			ORDER BY p.created_at ASC, p.name ASC`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var rec PolicyRecord
			if err := rows.Scan(&rec.ID, &rec.TenantID, &rec.Name, &rec.CreatedBy, &rec.CreatedAt, &rec.LatestVersion); err != nil {
				return err
			}
			out = append(out, rec)
		}
		return rows.Err()
	})
	if out == nil {
		out = []PolicyRecord{}
	}
	return out, err
}

// GetPolicy returns one policy in the tenant. Another tenant's id is not found.
func (db *DB) GetPolicy(ctx context.Context, tenantID, policyID string) (PolicyRecord, error) {
	if err := checkUUID(policyID); err != nil {
		return PolicyRecord{}, err
	}
	var rec PolicyRecord
	err := db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			SELECT p.id::text, p.tenant_id::text, p.name, p.created_by, p.created_at,
			       COALESCE((SELECT MAX(v.version) FROM policy_versions v WHERE v.policy_id = p.id), 0)
			FROM policies p WHERE p.id = $1`, policyID).Scan(
			&rec.ID, &rec.TenantID, &rec.Name, &rec.CreatedBy, &rec.CreatedAt, &rec.LatestVersion)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	})
	return rec, err
}

// ListPolicyVersions returns immutable versions in ascending order.
func (db *DB) ListPolicyVersions(ctx context.Context, tenantID, policyID string) ([]VersionRecord, error) {
	if err := checkUUID(policyID); err != nil {
		return nil, err
	}
	var out []VersionRecord
	err := db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		var one int
		err := tx.QueryRow(ctx, `SELECT 1 FROM policies WHERE id = $1`, policyID).Scan(&one)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT id::text, policy_id::text, version, document, created_by, created_at
			FROM policy_versions WHERE policy_id = $1
			ORDER BY version ASC`, policyID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var ver VersionRecord
			var raw string
			if err := rows.Scan(&ver.ID, &ver.PolicyID, &ver.Version, &raw, &ver.CreatedBy, &ver.CreatedAt); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(raw), &ver.Document); err != nil {
				return err
			}
			out = append(out, ver)
		}
		return rows.Err()
	})
	if out == nil {
		out = []VersionRecord{}
	}
	return out, err
}

func marshalDocument(doc policy.Document) (string, error) {
	if len(doc.BudgetRules) > 0 {
		canon, err := canonicalJSON(doc.BudgetRules)
		if err != nil {
			return "", err
		}
		doc.BudgetRules = canon
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
