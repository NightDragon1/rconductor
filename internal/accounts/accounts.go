// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package accounts is the job of the accounts without assignment
// (ROLE-017, D-124, D-139): such an account keeps no rights and is deleted
// when its countdown ends; before that it gets a mail 14, 7 and 2 days
// ahead, with SMTP and an address. Only an active assignment or the role
// of a server admin ends the countdown.
package accounts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
	"github.com/NightDragon1/rconductor/internal/users"
)

// Interval between two runs; the job only follows the countdown, it sets
// no deadline itself.
const Interval = time.Hour

// notices are the mails before the deletion, by their lead time, and the
// bit that records each in users.deletion_mails_sent.
var notices = []struct {
	lead time.Duration
	bit  int64
}{{14 * 24 * time.Hour, 1}, {7 * 24 * time.Hour, 2}, {2 * 24 * time.Hour, 4}}

// Mailer sends the notice before the deletion; it returns the category of
// a failure, or "".
type Mailer interface {
	SendDeletionNotice(ctx context.Context, userID, to string, at time.Time) string
}

// Result counts what a run did.
type Result struct {
	Started, Cleared, Mails, Deleted int
}

// Job runs the countdown.
type Job struct {
	st    *store.Store
	users *users.Service
	mail  Mailer
	log   *slog.Logger
	// mu keeps two runs (the schedule and a test hook) apart.
	mu sync.Mutex
}

// New returns the job; the clock is the one of the user service.
func New(st *store.Store, u *users.Service, mail Mailer, log *slog.Logger) *Job {
	return &Job{st: st, users: u, mail: mail, log: log}
}

// Run brings the countdowns up to date, sends the notices that are due and
// deletes the accounts whose countdown ended.
func (j *Job) Run(ctx context.Context) error {
	_, err := j.run(ctx)
	return err
}

func (j *Job) run(ctx context.Context) (Result, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	var res Result
	now := j.users.Now()
	q := j.st.Queries
	n, err := q.ClearAssignedCountdowns(ctx)
	if err != nil {
		return res, fmt.Errorf("clear countdowns: %w", err)
	}
	res.Cleared = int(n)
	n, err = q.StartMissingCountdowns(ctx, sql.NullString{String: now.Format(store.TimeLayout), Valid: true})
	if err != nil {
		return res, fmt.Errorf("start countdowns: %w", err)
	}
	res.Started = int(n)
	retention := j.users.UnassignedRetention(ctx)
	rows, err := q.ListUnassignedSince(ctx)
	if err != nil {
		return res, fmt.Errorf("list countdowns: %w", err)
	}
	var errs []error
	for _, r := range rows {
		since, err := time.Parse(store.TimeLayout, r.UnassignedSince.String)
		if err != nil {
			continue
		}
		due := since.Add(retention)
		if !now.Before(due) {
			ok, err := j.users.DeleteUnassigned(ctx, r.ID, r.UnassignedSince.String)
			if err != nil {
				errs = append(errs, err)
			} else if ok {
				res.Deleted++
			}
			continue
		}
		sent, send := r.DeletionMailsSent, false
		for _, nt := range notices {
			if sent&nt.bit != 0 || now.Before(due.Add(-nt.lead)) {
				continue
			}
			sent |= nt.bit
			// A notice whose lead time is half the countdown or more falls
			// with its start (D-139); of several due at once only the
			// last goes.
			send = retention >= 2*nt.lead
		}
		if sent == r.DeletionMailsSent {
			continue
		}
		if send && r.Email != "" {
			if j.mail.SendDeletionNotice(ctx, r.ID, r.Email, due) == "" {
				res.Mails++
			}
		}
		if err := q.MarkDeletionMails(ctx, sqlitedb.MarkDeletionMailsParams{DeletionMailsSent: sent, ID: r.ID, UnassignedSince: r.UnassignedSince}); err != nil {
			errs = append(errs, err)
		}
	}
	return res, errors.Join(errs...)
}

// Schedule runs the job at start and then every Interval until ctx ends.
// Failures are logged; the next run tries again.
func (j *Job) Schedule(ctx context.Context) {
	for {
		if _, err := j.run(ctx); err != nil && ctx.Err() == nil {
			j.log.Error("accounts job failed", slog.Any("err", err))
		}
		t := time.NewTimer(Interval)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}
