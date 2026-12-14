// Package dashboard computes the counts on the signed-in home page: a
// customer sees their organisation's work, platform staff see the queues
// and the ledger's anchoring progress.
package dashboard

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/auth"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/documents"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/proof"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/review"
)

// Summary is GET /dashboard/summary.
type Summary struct {
	Scope    string    `json:"scope"` // customer | staff
	Customer *Customer `json:"customer"`
	Staff    *Staff    `json:"staff"`
}

// Customer is the customer organisation's view.
type Customer struct {
	Properties                  int            `json:"properties"`
	Documents                   int            `json:"documents"`
	DocumentsWithUpdatesWaiting int            `json:"documentsWithUpdatesWaiting"`
	SubmissionsByStatus         map[string]int `json:"submissionsByStatus"`
	OpenSearchRequests          int            `json:"openSearchRequests"`
}

// Queue is the depth of a work queue.
type Queue struct {
	Depth              int        `json:"depth"`
	Overdue            int        `json:"overdue"`
	OldestWaitingSince *time.Time `json:"oldestWaitingSince,omitempty"`
	OldestDueAt        *time.Time `json:"oldestDueAt,omitempty"`
}

// Ledger is the anchoring progress.
type Ledger struct {
	HeadSeq            int64      `json:"headSeq"`
	UnanchoredEntries  int64      `json:"unanchoredEntries"`
	OldestUnanchoredAt *time.Time `json:"oldestUnanchoredAt"`
}

// Staff is the platform team's view.
type Staff struct {
	ReviewQueue   Queue  `json:"reviewQueue"`
	SourcingQueue Queue  `json:"sourcingQueue"`
	Ledger        Ledger `json:"ledger"`
}

// Service computes summaries.
type Service struct {
	pool *pgxpool.Pool
	docs *documents.Service
}

// NewService builds the service.
func NewService(pool *pgxpool.Pool, docs *documents.Service) *Service {
	return &Service{pool: pool, docs: docs}
}

// For returns the caller's summary.
func (s *Service) For(ctx context.Context, p *auth.Principal) (*Summary, error) {
	if p.IsPlatform() {
		st, err := s.staff(ctx)
		if err != nil {
			return nil, err
		}
		return &Summary{Scope: "staff", Staff: st}, nil
	}
	c, err := s.customer(ctx, p)
	if err != nil {
		return nil, err
	}
	return &Summary{Scope: "customer", Customer: c}, nil
}

func (s *Service) customer(ctx context.Context, p *auth.Principal) (*Customer, error) {
	c := &Customer{SubmissionsByStatus: map[string]int{}}
	for _, st := range review.Statuses {
		c.SubmissionsByStatus[st] = 0
	}
	if err := s.pool.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM portal.account_property WHERE organisation_id = $1),
		       (SELECT count(*) FROM portal.search_request WHERE organisation_id = $1 AND status IN ('open','sourcing'))`,
		p.OrgID).Scan(&c.Properties, &c.OpenSearchRequests); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT status, count(*) FROM portal.submission WHERE organisation_id = $1 GROUP BY status`, p.OrgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, err
		}
		c.SubmissionsByStatus[st] = n
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	c.Documents, c.DocumentsWithUpdatesWaiting, err = s.docs.Counts(ctx, p)
	return c, err
}

func (s *Service) staff(ctx context.Context) (*Staff, error) {
	st := &Staff{}
	var reviewOldest, sourcingOldest *time.Time
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*), count(*) FILTER (WHERE due_at < now()), min(submitted_at)
		  FROM portal.submission WHERE status IN ('submitted','in_review')`).
		Scan(&st.ReviewQueue.Depth, &st.ReviewQueue.Overdue, &reviewOldest); err != nil {
		return nil, err
	}
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*), count(*) FILTER (WHERE due_at < now()), min(due_at)
		  FROM portal.search_request WHERE status IN ('open','sourcing')`).
		Scan(&st.SourcingQueue.Depth, &st.SourcingQueue.Overdue, &sourcingOldest); err != nil {
		return nil, err
	}
	st.ReviewQueue.OldestWaitingSince, st.SourcingQueue.OldestDueAt = reviewOldest, sourcingOldest
	h, err := proof.GetHead(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	st.Ledger = Ledger{HeadSeq: h.LastSeq, UnanchoredEntries: h.LastSeq - h.AnchoredTo, OldestUnanchoredAt: h.OldestUnanchoredAt}
	return st, nil
}
