package store

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/razzie-cloud/collections/internal/ingest"
	"github.com/razzie-cloud/collections/internal/model"
)

type ChannelError string

func (e ChannelError) Error() string { return string(e) }

const (
	ErrCredential ChannelError = "invalid_credential"
	ErrPaused     ChannelError = "paused"
	ErrSchema     ChannelError = "schema_changed"
	ErrEvent      ChannelError = "event_conflict"
	ErrRecord     ChannelError = "invalid_record"
)

type Approval struct {
	ingest.Handoff
	CollectionID     string         `json:"collection_id"`
	SchemaRevision   int64          `json:"schema_revision"`
	Mapping          ingest.Mapping `json:"mapping"`
	Replace          bool           `json:"replace"`
	PreviousID       string         `json:"previous_id"`
	PreviousRevision int64          `json:"previous_revision"`
}
type Grant struct {
	ID               string        `json:"id"`
	CollectionID     string        `json:"collection_id"`
	Collection       string        `json:"collection"`
	Source           ingest.Source `json:"source"`
	Status           string        `json:"status"`
	Revision         int64         `json:"revision"`
	SchemaRevision   int64         `json:"schema_revision"`
	Created          time.Time     `json:"created_at"`
	Activated        *time.Time    `json:"activated_at"`
	LastAccepted     *time.Time    `json:"last_accepted_at"`
	Count            int64         `json:"accepted_count"`
	SourceURL        string        `json:"source_url"`
	owner            uuid.UUID
	origin, digest   string
	mapping          ingest.Mapping
	previous         sql.NullString
	previousRevision sql.NullInt64
	expired          bool
}

const grantColumns = `g.id,g.owner,g.collection_id,c.name,g.source,g.status,g.revision,g.schema_revision,g.created_at,g.activated_at,g.last_accepted_at,g.accepted_count,g.origin,g.secret_digest,g.mapping,g.previous_id,g.previous_revision,(g.created_at<=clock_timestamp()-interval '10 minutes')`

func scanGrant(row interface{ Scan(...any) error }) (g Grant, e error) {
	var source, mapping []byte
	e = row.Scan(&g.ID, &g.owner, &g.CollectionID, &g.Collection, &source, &g.Status, &g.Revision, &g.SchemaRevision, &g.Created, &g.Activated, &g.LastAccepted, &g.Count, &g.origin, &g.digest, &mapping, &g.previous, &g.previousRevision, &g.expired)
	if e == nil {
		e = model.Decode(source, &g.Source)
	}
	if e == nil {
		e = model.Decode(mapping, &g.mapping)
	}
	if e == nil && ingest.Origin(g.origin) && ingest.ID(g.Source.Monitor) {
		g.SourceURL = g.origin + "/monitors/" + g.Source.Monitor
	}
	return
}
func readGrant(ctx context.Context, q querier, o uuid.UUID, cid, id string, lock bool) (Grant, error) {
	stmt := `SELECT ` + grantColumns + ` FROM ingest_grants g JOIN collections c ON(c.owner,c.id)=(g.owner,g.collection_id) WHERE g.owner=$1 AND g.collection_id=$2 AND g.id=$3`
	if lock {
		stmt += " FOR UPDATE OF g"
	}
	return scanGrant(q.QueryRowContext(ctx, stmt, o, cid, id))
}
func (s *Store) Grants(ctx context.Context, o uuid.UUID) ([]Grant, error) {
	rows, e := s.db.QueryContext(ctx, `SELECT `+grantColumns+` FROM ingest_grants g JOIN collections c ON(c.owner,c.id)=(g.owner,g.collection_id) WHERE g.owner=$1 ORDER BY g.created_at DESC,g.id LIMIT 512`, o)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Grant{}
	for rows.Next() {
		g, e := scanGrant(rows)
		if e != nil {
			return nil, e
		}
		if g.Status == "inactive" && g.expired {
			g.Status = "revoked"
		}
		out = append(out, g)
	}
	return out, rows.Err()
}
func lockTargets(ctx context.Context, tx *sql.Tx, o uuid.UUID, ids ...string) error {
	sort.Strings(ids)
	prior := ""
	for _, id := range ids {
		if id == "" || id == prior {
			continue
		}
		if _, e := readCollection(ctx, tx, o, id, true); e != nil {
			return e
		}
		prior = id
	}
	return nil
}
func expireApprovals(ctx context.Context, tx *sql.Tx, o uuid.UUID) error {
	_, e := tx.ExecContext(ctx, `DELETE FROM ingest_approvals WHERE code_digest IN (SELECT code_digest FROM ingest_approvals WHERE owner=$1 AND expires_at<=clock_timestamp() LIMIT 100)`, o)
	if e != nil {
		return e
	}
	_, e = tx.ExecContext(ctx, `UPDATE ingest_grants SET status='revoked',revision=revision+1 WHERE id IN (SELECT id FROM ingest_grants WHERE owner=$1 AND status='inactive' AND created_at<=clock_timestamp()-interval '10 minutes' LIMIT 100)`, o)
	return e
}
func (s *Store) Approve(ctx context.Context, o uuid.UUID, in Approval, clients map[string]string) (string, error) {
	if !in.Source.Valid() || !ingest.Token(in.Challenge) || !model.ID(in.CollectionID) || in.SchemaRevision < 1 {
		return "", model.ErrInvalid
	}
	origin := clients[in.Client]
	if !ingest.Origin(origin) {
		return "", model.ErrInvalid
	}
	tx, e := s.begin(ctx, o)
	if e != nil {
		return "", e
	}
	defer tx.Rollback()
	if e = expireApprovals(ctx, tx, o); e != nil {
		return "", e
	}
	var oldID, oldCID string
	var oldRev int64
	e = tx.QueryRowContext(ctx, `SELECT id,collection_id,revision FROM ingest_grants WHERE owner=$1 AND client=$2 AND monitor=$3 AND status IN ('active','paused','stale')`, o, in.Client, in.Monitor).Scan(&oldID, &oldCID, &oldRev)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return "", e
	}
	if oldID != "" {
		if !in.Replace || in.PreviousID != oldID || in.PreviousRevision != oldRev {
			return "", model.ErrConflict
		}
	} else if in.PreviousID != "" || in.PreviousRevision != 0 || in.Replace {
		return "", model.ErrConflict
	}
	if e = lockTargets(ctx, tx, o, in.CollectionID, oldCID); e != nil {
		return "", e
	}
	c, e := readCollection(ctx, tx, o, in.CollectionID, false)
	if e != nil {
		return "", e
	}
	if c.SchemaRevision != in.SchemaRevision {
		return "", model.ErrConflict
	}
	if e = in.Mapping.Validate(c.Fields); e != nil {
		return "", e
	}
	var n int
	if e = tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM ingest_approvals WHERE owner=$1)+(SELECT count(*) FROM ingest_grants WHERE owner=$1 AND status='inactive')`, o).Scan(&n); e != nil {
		return "", e
	}
	if n >= 32 {
		return "", model.ErrLimit
	}
	code := ingest.Random()
	source, _ := json.Marshal(in.Source)
	mapping, _ := json.Marshal(in.Mapping)
	var prev any
	var rev any
	if oldID != "" {
		prev = oldID
		rev = oldRev
	}
	_, e = tx.ExecContext(ctx, `INSERT INTO ingest_approvals(owner,code_digest,client,origin,callback,source,challenge,collection_id,schema_revision,mapping,previous_id,previous_revision) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`, o, ingest.Digest([]byte(code)), in.Client, origin, origin+ingest.Callback, source, in.Challenge, c.ID, c.SchemaRevision, mapping, prev, rev)
	if e != nil {
		return "", e
	}
	if e = tx.Commit(); e != nil {
		return "", e
	}
	fragment := url.Values{"state": {in.State}, "code": {code}}
	return origin + ingest.Callback + "#" + fragment.Encode(), nil
}
func (s *Store) Exchange(ctx context.Context, in ingest.Exchange, clients map[string]string) (ingest.Credential, error) {
	var out ingest.Credential
	if !in.Source.Valid() || !ingest.ID(in.Owner) || !ingest.Token(in.Code) || !ingest.Token(in.Verifier) {
		return out, ErrCredential
	}
	o, _ := uuid.Parse(in.Owner)
	code := ingest.Digest([]byte(in.Code))
	var cid string
	// Code and owner resolution precedes owner locks. This read grants no access.
	if e := s.db.QueryRowContext(ctx, `SELECT collection_id FROM ingest_approvals WHERE owner=$1 AND code_digest=$2 AND expires_at>clock_timestamp()`, o, code).Scan(&cid); e != nil {
		if errors.Is(e, sql.ErrNoRows) {
			return out, ErrCredential
		}
		return out, e
	}
	tx, e := s.begin(ctx, o)
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	c, e := readCollection(ctx, tx, o, cid, true)
	if e != nil {
		return out, ErrCredential
	}
	var origin, callback, challenge string
	var source, mapping []byte
	var revision int64
	var prev sql.NullString
	var prevRev sql.NullInt64
	e = tx.QueryRowContext(ctx, `SELECT origin,callback,challenge,source,mapping,schema_revision,previous_id,previous_revision FROM ingest_approvals WHERE owner=$1 AND code_digest=$2 AND expires_at>clock_timestamp() FOR UPDATE`, o, code).Scan(&origin, &callback, &challenge, &source, &mapping, &revision, &prev, &prevRev)
	if e != nil {
		if errors.Is(e, sql.ErrNoRows) {
			return out, ErrCredential
		}
		return out, e
	}
	var bound ingest.Source
	if model.Decode(source, &bound) != nil || bound != in.Source || clients[in.Client] != origin || callback != origin+ingest.Callback || subtle.ConstantTimeCompare([]byte(challenge), []byte(ingest.Challenge(in.Verifier))) != 1 || c.SchemaRevision != revision {
		return out, ErrCredential
	}
	out = ingest.Credential{GrantID: uuid.NewString(), Secret: ingest.Random(), Collection: c.Name}
	_, e = tx.ExecContext(ctx, `INSERT INTO ingest_grants(id,owner,collection_id,schema_revision,client,origin,monitor,source,mapping,secret_digest,status,previous_id,previous_revision) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'inactive',$11,$12)`, out.GrantID, o, cid, revision, in.Client, origin, in.Monitor, source, mapping, ingest.Digest([]byte(out.Secret)), prev, prevRev)
	if e != nil {
		return ingest.Credential{}, e
	}
	if _, e = tx.ExecContext(ctx, `DELETE FROM ingest_approvals WHERE owner=$1 AND code_digest=$2`, o, code); e != nil {
		return ingest.Credential{}, e
	}
	if e = tx.Commit(); e != nil {
		return ingest.Credential{}, e
	}
	return out, nil
}
func registered(g Grant, secret string, clients map[string]string) bool {
	return ingest.Token(secret) && subtle.ConstantTimeCompare([]byte(g.digest), []byte(ingest.Digest([]byte(secret)))) == 1 && g.Status != "revoked" && clients[g.Source.Client] == g.origin && ingest.Origin(g.origin) && !(g.Status == "inactive" && g.expired)
}

// Only credential resolution performs global grant lookup. Every subsequent read
// and mutation includes the derived owner and collection.
func (s *Store) resolveCredential(ctx context.Context, id, secret string, clients map[string]string) (Grant, error) {
	if !ingest.ID(id) || !ingest.Token(secret) {
		return Grant{}, ErrCredential
	}
	g, e := scanGrant(s.db.QueryRowContext(ctx, `SELECT `+grantColumns+` FROM ingest_grants g JOIN collections c ON(c.owner,c.id)=(g.owner,g.collection_id) WHERE g.id=$1`, id))
	if errors.Is(e, sql.ErrNoRows) || e == nil && !registered(g, secret, clients) {
		return Grant{}, ErrCredential
	}
	return g, e
}
func (s *Store) ChannelControl(ctx context.Context, id, secret, action string, clients map[string]string) error {
	g, e := s.resolveCredential(ctx, id, secret, clients)
	if e != nil {
		return e
	}
	tx, e := s.begin(ctx, g.owner)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	oldCID := ""
	if g.previous.Valid {
		e = tx.QueryRowContext(ctx, `SELECT collection_id FROM ingest_grants WHERE owner=$1 AND id=$2`, g.owner, g.previous.String).Scan(&oldCID)
		if e != nil && !errors.Is(e, sql.ErrNoRows) {
			return e
		}
	}
	if e = lockTargets(ctx, tx, g.owner, g.CollectionID, oldCID); e != nil {
		return ErrCredential
	}
	g, e = readGrant(ctx, tx, g.owner, g.CollectionID, id, true)
	if e != nil || !registered(g, secret, clients) {
		return ErrCredential
	}
	if action == "revoke" {
		if e = revokeGrant(ctx, tx, g); e != nil {
			return e
		}
		return tx.Commit()
	}
	if action != "activate" {
		return model.ErrInvalid
	}
	if g.Status == "active" {
		return nil
	}
	if g.Status != "inactive" {
		return ErrCredential
	}
	c, e := readCollection(ctx, tx, g.owner, g.CollectionID, false)
	if e != nil {
		return e
	}
	if c.SchemaRevision != g.SchemaRevision {
		return ErrSchema
	}
	var liveID string
	var liveRev int64
	e = tx.QueryRowContext(ctx, `SELECT id,revision FROM ingest_grants WHERE owner=$1 AND client=$2 AND monitor=$3 AND status IN ('active','paused','stale') FOR UPDATE`, g.owner, g.Source.Client, g.Source.Monitor).Scan(&liveID, &liveRev)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return e
	}
	if g.previous.Valid {
		if liveID != g.previous.String || liveRev != g.previousRevision.Int64 {
			return model.ErrConflict
		}
		old, e := readGrant(ctx, tx, g.owner, oldCID, liveID, false)
		if e != nil {
			return e
		}
		if e = revokeGrant(ctx, tx, old); e != nil {
			return e
		}
	} else if liveID != "" {
		return model.ErrConflict
	}
	if _, e = tx.ExecContext(ctx, `UPDATE ingest_grants SET status='active',revision=revision+1,activated_at=clock_timestamp() WHERE owner=$1 AND collection_id=$2 AND id=$3`, g.owner, g.CollectionID, g.ID); e != nil {
		return e
	}
	return tx.Commit()
}
func revokeGrant(ctx context.Context, tx *sql.Tx, g Grant) error {
	if _, e := tx.ExecContext(ctx, `UPDATE ingest_grants SET status='revoked',revision=revision+1 WHERE owner=$1 AND collection_id=$2 AND id=$3 AND status!='revoked'`, g.owner, g.CollectionID, g.ID); e != nil {
		return e
	}
	_, e := tx.ExecContext(ctx, `DELETE FROM ingest_receipts WHERE owner=$1 AND collection_id=$2 AND grant_id=$3`, g.owner, g.CollectionID, g.ID)
	return e
}
func (s *Store) ManageGrant(ctx context.Context, o uuid.UUID, id string, revision int64, action string, confirm bool) error {
	if !ingest.ID(id) {
		return sql.ErrNoRows
	}
	tx, e := s.begin(ctx, o)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var cid string
	if e = tx.QueryRowContext(ctx, `SELECT collection_id FROM ingest_grants WHERE owner=$1 AND id=$2`, o, id).Scan(&cid); e != nil {
		return e
	}
	c, e := readCollection(ctx, tx, o, cid, true)
	if e != nil {
		return e
	}
	g, e := readGrant(ctx, tx, o, cid, id, true)
	if e != nil {
		return e
	}
	if g.Revision != revision {
		return model.ErrConflict
	}
	switch action {
	case "revoke":
		if !confirm {
			return model.ErrInvalid
		}
		e = revokeGrant(ctx, tx, g)
	case "pause", "resume":
		next, expected := "paused", "active"
		if action == "resume" {
			next, expected = "active", "paused"
		}
		if g.Status != expected || c.SchemaRevision != g.SchemaRevision {
			return model.ErrConflict
		}
		_, e = tx.ExecContext(ctx, `UPDATE ingest_grants SET status=$4,revision=revision+1 WHERE owner=$1 AND collection_id=$2 AND id=$3`, o, cid, id, next)
	default:
		return model.ErrInvalid
	}
	if e != nil {
		return e
	}
	return tx.Commit()
}
func (s *Store) AppendEvent(ctx context.Context, in ingest.Event, raw []byte, secret string, clients map[string]string) error {
	g, e := s.resolveCredential(ctx, in.GrantID, secret, clients)
	if e != nil {
		return e
	}
	observed, e := ingest.Time(in.ObservedAt)
	if e != nil || !ingest.ID(in.EventID) || len(in.Data) == 0 {
		return model.ErrInvalid
	}
	tx, e := s.begin(ctx, g.owner)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	c, e := readCollection(ctx, tx, g.owner, g.CollectionID, true)
	if e != nil {
		return ErrCredential
	}
	g, e = readGrant(ctx, tx, g.owner, g.CollectionID, g.ID, true)
	if e != nil || !registered(g, secret, clients) {
		return ErrCredential
	}
	// Receipts survive history expiry, record deletion, pauses and schema changes.
	var digest string
	e = tx.QueryRowContext(ctx, `SELECT digest FROM ingest_receipts WHERE owner=$1 AND collection_id=$2 AND grant_id=$3 AND event_id=$4`, g.owner, g.CollectionID, g.ID, in.EventID).Scan(&digest)
	if e == nil {
		if digest != ingest.Digest(raw) {
			return ErrEvent
		}
		return nil
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return e
	}
	if g.Status == "paused" {
		return ErrPaused
	}
	if g.Status == "stale" || g.SchemaRevision != c.SchemaRevision {
		return ErrSchema
	}
	if g.Status != "active" {
		return ErrCredential
	}
	values, e := g.mapping.Apply(c.Fields, in.Data, observed)
	if e != nil {
		if errors.Is(e, model.ErrLimit) {
			return ErrRecord
		}
		return e
	}
	if _, e = s.appendRows(ctx, tx, g.owner, c, []model.Values{values}); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, `INSERT INTO ingest_receipts(owner,collection_id,grant_id,event_id,digest) VALUES($1,$2,$3,$4,$5)`, g.owner, g.CollectionID, g.ID, in.EventID, ingest.Digest(raw)); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, `UPDATE ingest_grants SET accepted_count=accepted_count+1,last_accepted_at=clock_timestamp() WHERE owner=$1 AND collection_id=$2 AND id=$3`, g.owner, g.CollectionID, g.ID); e != nil {
		return e
	}
	return tx.Commit()
}
