package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/ids"
)

// Service implements login, logout, sign-up and session lookup.
type Service struct {
	pool    *pgxpool.Pool
	ttl     time.Duration
	limiter *Limiter
	now     func() time.Time
}

// NewService builds the auth service.
func NewService(pool *pgxpool.Pool, ttl time.Duration) *Service {
	return &Service{pool: pool, ttl: ttl, limiter: NewLimiter(10, time.Minute), now: time.Now}
}

// Session is what a successful login returns. Token goes in the cookie (or a
// Bearer header for API clients); only its SHA-256 is stored.
type Session struct {
	Token     string
	CSRFToken string
	ExpiresAt time.Time
	Principal *Principal
}

var errBadLogin = apperr.Invalid("email or password is incorrect")

// Login checks credentials and creates a session. clientKey (usually the
// client IP) feeds the rate limiter together with the email.
func (s *Service) Login(ctx context.Context, email, password, clientKey string) (*Session, error) {
	email = normaliseEmail(email)
	if !s.limiter.Allow(clientKey + "|" + email) {
		return nil, &apperr.Error{Kind: apperr.KindConflict, Message: "too many attempts, try again in a minute"}
	}
	var actorID uuid.UUID
	var hash *string
	err := s.pool.QueryRow(ctx, `
		SELECT c.actor_id, c.password_hash
		  FROM pii.login_credential c
		  JOIN registry.actor a ON a.id = c.actor_id
		  JOIN registry.organisation o ON o.id = a.organisation_id
		 WHERE c.email = $1 AND a.is_active AND o.is_active`, email).Scan(&actorID, &hash)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if !checkPassword(hash, password) {
		return nil, errBadLogin
	}
	return s.createSession(ctx, actorID)
}

func (s *Service) createSession(ctx context.Context, actorID uuid.UUID) (*Session, error) {
	token, err := randomToken()
	if err != nil {
		return nil, err
	}
	csrf, err := randomToken()
	if err != nil {
		return nil, err
	}
	now := s.now()
	exp := now.Add(s.ttl)
	th := hashToken(token)
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO iam.session (token_hash, actor_id, csrf_token, created_at, expires_at)
		VALUES ($1, $2, $3, $4, $5)`, th[:], actorID, csrf, now, exp); err != nil {
		return nil, err
	}
	p, err := s.loadPrincipal(ctx, actorID)
	if err != nil {
		return nil, err
	}
	return &Session{Token: token, CSRFToken: csrf, ExpiresAt: exp, Principal: p}, nil
}

// Authenticate resolves a session token. It returns (nil, "", nil) for an
// unknown, expired or revoked token, so callers treat that as anonymous.
func (s *Service) Authenticate(ctx context.Context, token string) (*Principal, string, error) {
	if token == "" || len(token) > 128 {
		return nil, "", nil
	}
	th := hashToken(token)
	var actorID uuid.UUID
	var csrf string
	err := s.pool.QueryRow(ctx, `
		SELECT s.actor_id, s.csrf_token
		  FROM iam.session s
		  JOIN registry.actor a ON a.id = s.actor_id
		  JOIN registry.organisation o ON o.id = a.organisation_id
		 WHERE s.token_hash = $1 AND s.revoked_at IS NULL AND s.expires_at > now()
		   AND a.is_active AND o.is_active`, th[:]).Scan(&actorID, &csrf)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	p, err := s.loadPrincipal(ctx, actorID)
	return p, csrf, err
}

// Logout revokes the session behind token. Unknown tokens are ignored.
func (s *Service) Logout(ctx context.Context, token string) error {
	th := hashToken(token)
	_, err := s.pool.Exec(ctx, `UPDATE iam.session SET revoked_at = now() WHERE token_hash = $1 AND revoked_at IS NULL`, th[:])
	return err
}

// PurgeExpiredSessions deletes sessions that expired more than a day ago.
func (s *Service) PurgeExpiredSessions(ctx context.Context) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM iam.session WHERE expires_at < now() - interval '1 day'`)
	return tag.RowsAffected(), err
}

func (s *Service) loadPrincipal(ctx context.Context, actorID uuid.UUID) (*Principal, error) {
	p := &Principal{ActorID: actorID}
	var name, email *string
	err := s.pool.QueryRow(ctx, `
		SELECT a.organisation_id, o.kind, o.legal_name, a.role, pt.display_name, c.email
		  FROM registry.actor a
		  JOIN registry.organisation o ON o.id = a.organisation_id
		  LEFT JOIN pii.party pt ON pt.id = a.party_id
		  LEFT JOIN pii.login_credential c ON c.actor_id = a.id
		 WHERE a.id = $1`, actorID).Scan(&p.OrgID, &p.OrgKind, &p.OrgName, &p.Role, &name, &email)
	if err != nil {
		return nil, fmt.Errorf("load principal: %w", err)
	}
	if name != nil {
		p.DisplayName = *name
	}
	if email != nil {
		p.Email = *email
	}
	return p, nil
}

// SignupInput is a self-service registration: a new customer organisation
// with the caller as its admin.
type SignupInput struct {
	OrgKind  string // "individual" | "law_firm" | "broker"
	OrgName  string
	Name     string
	Email    string
	Password string
}

var shortCodeClean = regexp.MustCompile(`[^A-Z0-9]+`)

// Signup creates an organisation, a person, an admin actor and a credential
// in one transaction, then logs the user in.
func (s *Service) Signup(ctx context.Context, in SignupInput) (*Session, error) {
	switch in.OrgKind {
	case "individual", "law_firm", "broker":
	default:
		return nil, apperr.Invalid("account type must be individual, law firm or broker")
	}
	in.Name = strings.TrimSpace(in.Name)
	in.OrgName = strings.TrimSpace(in.OrgName)
	if in.OrgKind == "individual" {
		in.OrgName = in.Name
	}
	if in.Name == "" || len(in.Name) > 200 || in.OrgName == "" || len(in.OrgName) > 200 {
		return nil, apperr.Invalid("name and organisation name are required (max 200 characters)")
	}
	email := normaliseEmail(in.Email)
	if _, err := mail.ParseAddress(email); err != nil || len(email) > 254 {
		return nil, apperr.Invalid("enter a valid email address")
	}
	hash, err := HashPassword(in.Password)
	if err != nil {
		return nil, err
	}
	actorID := ids.New()
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		orgID := ids.New()
		if _, err := tx.Exec(ctx, `INSERT INTO registry.organisation (id, kind, legal_name, short_code) VALUES ($1,$2,$3,$4)`,
			orgID, in.OrgKind, in.OrgName, shortCode(in.OrgName, orgID)); err != nil {
			return err
		}
		partyID := ids.New()
		if _, err := tx.Exec(ctx, `INSERT INTO pii.party (id, kind, display_name, name_normalised, contact_email) VALUES ($1,'individual',$2,upper($2),$3)`,
			partyID, in.Name, email); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO registry.actor (id, organisation_id, kind, role, party_id) VALUES ($1,$2,'user','customer_admin',$3)`,
			actorID, orgID, partyID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO pii.login_credential (actor_id, email, password_hash) VALUES ($1,$2,$3)`,
			actorID, email, hash)
		return err
	})
	if db.PgCode(err) == db.CodeUniqueViolation && db.ConstraintName(err) == "login_credential_email_uq" {
		// Telling the caller the email exists is an enumeration leak, but the
		// alternative (silent success + email) needs outbound email, which the
		// prototype does not have. Accepted for now; see PR notes.
		return nil, apperr.Conflict("an account with this email already exists")
	}
	if err != nil {
		return nil, err
	}
	return s.createSession(ctx, actorID)
}

// CreateUser adds a user to an existing organisation (seed and admin use).
func CreateUser(ctx context.Context, tx pgx.Tx, orgID uuid.UUID, role Role, name, email, password string) (uuid.UUID, error) {
	hash, err := HashPassword(password)
	if err != nil {
		return uuid.Nil, err
	}
	partyID, actorID := ids.New(), ids.New()
	email = normaliseEmail(email)
	if _, err := tx.Exec(ctx, `INSERT INTO pii.party (id, kind, display_name, name_normalised, contact_email) VALUES ($1,'individual',$2,upper($2),$3)`,
		partyID, name, email); err != nil {
		return uuid.Nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO registry.actor (id, organisation_id, kind, role, party_id) VALUES ($1,$2,'user',$3,$4)`,
		actorID, orgID, string(role), partyID); err != nil {
		return uuid.Nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO pii.login_credential (actor_id, email, password_hash) VALUES ($1,$2,$3)`,
		actorID, email, hash); err != nil {
		return uuid.Nil, err
	}
	return actorID, nil
}

func normaliseEmail(e string) string { return strings.ToLower(strings.TrimSpace(e)) }

func shortCode(name string, id uuid.UUID) string {
	base := shortCodeClean.ReplaceAllString(strings.ToUpper(name), "_")
	base = strings.Trim(base, "_")
	if len(base) > 12 {
		base = base[:12]
	}
	if len(base) < 2 {
		base = "ORG"
	}
	// suffix from the random tail of the UUIDv7 keeps codes unique without a lookup
	return base + "_" + strings.ToUpper(id.String()[30:36])
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(t string) [32]byte { return sha256.Sum256([]byte(t)) }
