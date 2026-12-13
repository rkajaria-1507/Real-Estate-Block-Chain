package iam

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/ids"
)

// PlatformOrgCode is the short code of the platform organisation when the
// bootstrap creates it.
const PlatformOrgCode = "PLATFORM"

// GrantPlatformAdmin links an identity-provider subject to the platform
// organisation as platform_admin, creating that organisation if the
// database has none. It is the operator bootstrap (cmd/ctl): the first
// admin cannot be invited by anyone. It refuses a subject that is active in
// another organisation.
func GrantPlatformAdmin(ctx context.Context, pool *pgxpool.Pool, subject, email, name string) (uuid.UUID, error) {
	subject, email, name = strings.TrimSpace(subject), NormaliseEmail(email), strings.TrimSpace(name)
	if _, err := uuid.Parse(subject); err != nil {
		return uuid.Nil, errors.New("--subject must be the user's UUID from Supabase Auth")
	}
	if !strings.Contains(email, "@") || len(email) > 254 {
		return uuid.Nil, errors.New("--email must be an email address")
	}
	if name == "" || utf8.RuneCountInString(name) > 200 {
		return uuid.Nil, errors.New("--name is required (max 200 characters)")
	}
	var actorID uuid.UUID
	err := db.InTx(ctx, pool, func(tx pgx.Tx) error {
		var org uuid.UUID
		err := tx.QueryRow(ctx, `SELECT id FROM registry.organisation WHERE kind = 'platform'`).Scan(&org)
		if errors.Is(err, pgx.ErrNoRows) {
			org = ids.New()
			if _, err := tx.Exec(ctx, `INSERT INTO registry.organisation (id, kind, legal_name, short_code)
			                            VALUES ($1,'platform','Dalil platform team',$2)`, org, PlatformOrgCode); err != nil {
				return err
			}
			if err := audit(ctx, tx, nil, "organisation.create", &org, "organisation", &org, map[string]any{"kind": "platform", "via": "ctl"}); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		var existing uuid.UUID
		var existingOrg uuid.UUID
		var active bool
		err = tx.QueryRow(ctx, `SELECT id, organisation_id, is_active FROM registry.actor WHERE external_subject = $1
		                         ORDER BY is_active DESC, (organisation_id = $2) DESC LIMIT 1`, subject, org).
			Scan(&existing, &existingOrg, &active)
		switch {
		case err == nil && existingOrg != org && active:
			return fmt.Errorf("subject %s is an active member of another organisation; deactivate that membership first", subject)
		case err == nil && existingOrg == org:
			actorID = existing
			if _, err := tx.Exec(ctx, `UPDATE registry.actor SET role = 'platform_admin', is_active = true WHERE id = $1`, actorID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE pii.party SET display_name = $2, name_normalised = upper($2), contact_email = $3
			                            WHERE id = (SELECT party_id FROM registry.actor WHERE id = $1) AND erased_at IS NULL`,
				actorID, name, email); err != nil {
				return err
			}
		case err == nil || errors.Is(err, pgx.ErrNoRows):
			partyID := ids.New()
			actorID = ids.New()
			if _, err := tx.Exec(ctx, `INSERT INTO pii.party (id, kind, display_name, name_normalised, contact_email)
			                            VALUES ($1,'individual',$2,upper($2),$3)`, partyID, name, email); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO registry.actor (id, organisation_id, kind, role, external_subject, party_id)
			                            VALUES ($1,$2,'user','platform_admin',$3,$4)`, actorID, org, subject, partyID); err != nil {
				return err
			}
		default:
			return err
		}
		return audit(ctx, tx, nil, "operator.grant_platform_admin", &org, "actor", &actorID, nil)
	})
	return actorID, err
}
