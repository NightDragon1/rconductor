// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package mail

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/NightDragon1/rconductor/internal/audit"
	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
	"github.com/NightDragon1/rconductor/internal/users"
)

// Trust in the certificate of the SMTP server (NFR-017, D-210): the public
// CAs of the system, a root CA of the admin's own, or one pinned
// certificate.
const (
	TrustPublic = "public"
	TrustCA     = "ca"
	TrustPin    = "pin"
)

// Categories of a failed mail that say more about the connection (FB-2).
const (
	CategoryNoSTARTTLS  = "no_starttls"
	CategoryUntrusted   = "untrusted"
	CategoryPinMissing  = "pin_missing"
	CategoryPinMismatch = "pin_mismatch"
)

// The trust lives in settings keys of its own (D-217).
const (
	settingTrust = "smtp.trust"
	settingCA    = "smtp.ca_pem"
	settingPin   = "smtp.pin_sha256"
	// maxCA is the largest PEM or download of a CA (D-217).
	maxCA = 64 << 10
	// maxRedirects on the same host when a CA is fetched.
	maxRedirects = 5
)

// CertInfo shows a certificate without its content: subject, issuer,
// SHA-256 fingerprint and end of validity.
type CertInfo struct {
	Subject, Issuer, SHA256 string
	NotAfter                time.Time
}

func certInfo(c *x509.Certificate) *CertInfo {
	if c == nil {
		return nil
	}
	return &CertInfo{Subject: c.Subject.String(), Issuer: c.Issuer.String(), SHA256: Fingerprint(c.Raw), NotAfter: c.NotAfter.UTC()}
}

// Fingerprint is the SHA-256 of a DER certificate, upper-case hex with
// colons.
func Fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return colons(hex.EncodeToString(sum[:]))
}

func colons(h string) string {
	h = strings.ToUpper(h)
	parts := make([]string, 0, len(h)/2)
	for i := 0; i+1 < len(h); i += 2 {
		parts = append(parts, h[i:i+2])
	}
	return strings.Join(parts, ":")
}

// normalFingerprint takes hex with or without colons, in any case.
func normalFingerprint(v string) (string, error) {
	h := strings.ReplaceAll(v, ":", "")
	if len(h) != 2*sha256.Size {
		return "", &users.InvalidError{Code: "smtp.fingerprint_length", Detail: "a SHA-256 fingerprint has 64 hex digits", Params: map[string]any{"digits": 2 * sha256.Size}}
	}
	if _, err := hex.DecodeString(h); err != nil {
		return "", &users.InvalidError{Code: "smtp.fingerprint_digits", Detail: "a SHA-256 fingerprint has only hex digits"}
	}
	return colons(h), nil
}

// parseCA accepts exactly one CA certificate as PEM, or as DER when der
// is set (a download), and returns it with its PEM.
func parseCA(data []byte, der bool) (*x509.Certificate, string, error) {
	if len(data) > maxCA {
		return nil, "", &users.InvalidError{Code: "smtp.ca_too_large", Detail: "the certificate is larger than 64 KiB", Params: map[string]any{"max": maxCA >> 10}}
	}
	block, rest := pem.Decode(data)
	switch {
	case block != nil && block.Type == "CERTIFICATE" && len(bytes.TrimSpace(rest)) == 0:
		data = block.Bytes
	case block != nil && block.Type == "CERTIFICATE":
		return nil, "", &users.InvalidError{Code: "smtp.ca_one", Detail: "give exactly one certificate"}
	case block != nil || !der:
		return nil, "", &users.InvalidError{Code: "smtp.ca_not_pem", Detail: "not a PEM certificate"}
	}
	c, err := x509.ParseCertificate(data)
	if err != nil {
		return nil, "", &users.InvalidError{Code: "smtp.ca_unreadable", Detail: "the certificate cannot be read"}
	}
	if !c.BasicConstraintsValid || !c.IsCA {
		// The certificate comes along for the audit of the refusal (F-177).
		return c, "", &users.InvalidError{Code: "smtp.ca_not_ca", Detail: "the certificate is not a CA certificate"}
	}
	return c, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})), nil
}

// trustSetup is what the settings keys hold; missing keys are the
// defaults: public CAs, no CA, no pin.
type trustSetup struct {
	mode, caPEM, pin string
}

func readTrust(ctx context.Context, q *sqlitedb.Queries) (trustSetup, error) {
	t := trustSetup{mode: TrustPublic}
	for key, dst := range map[string]*string{settingTrust: &t.mode, settingCA: &t.caPEM, settingPin: &t.pin} {
		v, err := q.GetSetting(ctx, sqlitedb.GetSettingParams{Key: key, ScopeType: store.ScopeGlobal})
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return trustSetup{}, err
		}
		if err := json.Unmarshal([]byte(v), dst); err != nil {
			return trustSetup{}, fmt.Errorf("decode setting %s: %w", key, err)
		}
	}
	return t, nil
}

func writeSetting(ctx context.Context, q *sqlitedb.Queries, key, value string) error {
	id, err := store.NewID()
	if err != nil {
		return err
	}
	b, _ := json.Marshal(value)
	return q.UpsertScopedSetting(ctx, sqlitedb.UpsertScopedSettingParams{
		ID: id, Key: key, Value: string(b), ScopeType: store.ScopeGlobal, UpdatedAt: store.Now(),
	})
}

// caCert reads the stored CA, or nil.
func (t trustSetup) caCert() *x509.Certificate {
	if t.caPEM == "" {
		return nil
	}
	c, _, err := parseCA([]byte(t.caPEM), false)
	if err != nil {
		return nil
	}
	return c
}

func certAudit(c *x509.Certificate) any {
	if c == nil {
		return nil
	}
	return map[string]string{"subject": c.Subject.String(), "sha256": Fingerprint(c.Raw)}
}

// SetCA stores the root CA the panel trusts with trust ca, or removes it
// with an empty PEM; RCON admin only. A confirmed fingerprint must match.
// The audit names subject and fingerprint, never the certificate (D-217,
// SEC-012).
func (s *Service) SetCA(ctx context.Context, req users.Request, pemText string, confirmed *string) (View, error) {
	if req.Actor.Role != perm.RCONAdmin {
		return View{}, s.denied(ctx, req, "settings.smtp.ca")
	}
	var next *x509.Certificate
	if pemText != "" {
		c, normal, err := parseCA([]byte(pemText), false)
		if err != nil {
			return View{}, err
		}
		if confirmed != nil {
			want, err := normalFingerprint(*confirmed)
			if err != nil || want != Fingerprint(c.Raw) {
				return View{}, &users.InvalidError{Code: "smtp.ca_not_confirmed", Detail: "the certificate is not the one confirmed"}
			}
		}
		next, pemText = c, normal
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return View{}, err
	}
	defer func() { _ = tx.Rollback() }()
	q := sqlitedb.New(tx)
	cur, err := readTrust(ctx, q)
	if err != nil {
		return View{}, err
	}
	if next == nil && cur.mode == TrustCA {
		return View{}, &users.InvalidError{Code: "smtp.ca_in_use", Detail: "the CA is in use; choose another trust first"}
	}
	if err := writeSetting(ctx, q, settingCA, pemText); err != nil {
		return View{}, err
	}
	if _, err := audit.Write(ctx, tx, audit.Entry{
		Kind: audit.KindAdmin, ActorID: req.Actor.ID, ActorRole: string(req.Actor.Role), SessionID: req.SessionID,
		TargetType: "settings", Action: "settings.smtp.ca", Result: audit.ResultOK,
		Payload: map[string]any{"from": certAudit(cur.caCert()), "to": certAudit(next)},
	}); err != nil {
		return View{}, err
	}
	if err := tx.Commit(); err != nil {
		return View{}, err
	}
	return s.Get(ctx, req)
}

// Fetched is a CA read from a URL, to be confirmed by its fingerprint.
type Fetched struct {
	PEM  string
	Cert CertInfo
}

var errRedirect = errors.New("redirect to another host")

// FetchCA reads a root CA once from an https URL and stores nothing; RCON
// admin only, within smtp.timeout, at most 64 KiB, redirects only on the
// same host, and counted to the limit of the test mail (D-217).
func (s *Service) FetchCA(ctx context.Context, req users.Request, raw string) (Fetched, error) {
	if req.Actor.Role != perm.RCONAdmin {
		return Fetched{}, s.denied(ctx, req, "settings.smtp.ca_fetch")
	}
	host := ""
	if u, err := url.Parse(raw); err == nil {
		host = u.Hostname()
	}
	got, seen, err := s.fetchCA(ctx, req, raw)
	var inv *users.InvalidError
	if errors.As(err, &inv) {
		// A refusal is audited like a success, with what was read (D-226).
		payload := map[string]string{"host": host}
		if seen != nil {
			payload["subject"], payload["sha256"] = seen.Subject.String(), Fingerprint(seen.Raw)
		}
		if _, aerr := audit.Write(ctx, s.st.DB, audit.Entry{
			Kind: audit.KindAdmin, ActorID: req.Actor.ID, ActorRole: string(req.Actor.Role), SessionID: req.SessionID,
			TargetType: "settings", Action: "settings.smtp.ca_fetch", Result: audit.ResultDenied, Reason: "invalid",
			Payload: payload,
		}); aerr != nil {
			return Fetched{}, aerr
		}
	}
	return got, err
}

// fetchCA downloads and checks the CA; seen is a certificate read before
// a refusal, for the audit.
func (s *Service) fetchCA(ctx context.Context, req users.Request, raw string) (_ Fetched, seen *x509.Certificate, _ error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || u.Scheme != "https" || u.Host == "" || u.User != nil || hasControl(raw) {
		return Fetched{}, nil, &users.InvalidError{Code: "smtp.ca_url", Detail: "give an https URL without user or password"}
	}
	if !s.take(ctx, req.Actor.ID) {
		return Fetched{}, nil, ErrRateLimited
	}
	client := &http.Client{
		Timeout: s.duration(ctx),
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: s.roots},
		},
		CheckRedirect: func(next *http.Request, via []*http.Request) error {
			if next.URL.Scheme != "https" || !strings.EqualFold(next.URL.Host, via[0].URL.Host) || len(via) > maxRedirects {
				return errRedirect
			}
			return nil
		},
	}
	defer client.CloseIdleConnections()
	hreq, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return Fetched{}, nil, &users.InvalidError{Code: "smtp.ca_url_https", Detail: "give an https URL"}
	}
	resp, err := client.Do(hreq)
	if err != nil {
		return Fetched{}, nil, fetchProblem(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return Fetched{}, nil, &users.InvalidError{Code: "smtp.ca_http_status", Detail: fmt.Sprintf("the URL answered with HTTP %d", resp.StatusCode), Params: map[string]any{"status": resp.StatusCode}}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxCA+1))
	if err != nil {
		return Fetched{}, nil, fetchProblem(err)
	}
	c, normal, err := parseCA(body, true)
	if err != nil {
		return Fetched{}, c, err
	}
	if _, err := audit.Write(ctx, s.st.DB, audit.Entry{
		Kind: audit.KindAdmin, ActorID: req.Actor.ID, ActorRole: string(req.Actor.Role), SessionID: req.SessionID,
		TargetType: "settings", Action: "settings.smtp.ca_fetch", Result: audit.ResultOK,
		Payload: map[string]string{"host": u.Hostname(), "subject": c.Subject.String(), "sha256": Fingerprint(c.Raw)},
	}); err != nil {
		return Fetched{}, nil, err
	}
	return Fetched{PEM: normal, Cert: *certInfo(c)}, nil, nil
}

// fetchProblem names why a download failed, without the server's words.
func fetchProblem(err error) error {
	var ua x509.UnknownAuthorityError
	var he x509.HostnameError
	switch {
	case errors.Is(err, errRedirect):
		return &users.InvalidError{Code: "smtp.ca_redirect", Detail: "the URL redirects to another host"}
	case connectCategory(err) == CategoryTimeout:
		return &users.InvalidError{Code: "smtp.ca_timeout", Detail: "the URL did not answer in time"}
	case errors.As(err, &ua), errors.As(err, &he):
		return &users.InvalidError{Code: "smtp.ca_untrusted", Detail: "the certificate of the URL's site is not trusted"}
	}
	return &users.InvalidError{Code: "smtp.ca_fetch", Detail: "the URL could not be read"}
}

// Probe connects with the saved setup, reads the server's certificate and
// sends nothing; RCON admin only, counted to the limit of the test mail
// (D-217).
func (s *Service) Probe(ctx context.Context, req users.Request) (Result, error) {
	if req.Actor.Role != perm.RCONAdmin {
		return Result{}, s.denied(ctx, req, "settings.smtp.probe")
	}
	if !s.take(ctx, req.Actor.ID) {
		return Result{}, ErrRateLimited
	}
	r, err := s.st.Queries.GetSMTPSettings(ctx)
	if err != nil {
		return Result{}, err
	}
	switch {
	case r.Host == "":
		return Result{Category: CategoryConnect}, nil
	case r.Encryption == EncryptionNone:
		return Result{Category: CategoryTLS}, nil
	}
	d, f := s.spec(ctx, r)
	if f != nil {
		return f.result(), nil
	}
	sctx, cancel := context.WithTimeout(ctx, d.timeout)
	defer cancel()
	sess, err := open(sctx, d)
	if err != nil {
		return resultOf(err), nil
	}
	defer sess.close()
	_ = sess.c.Quit()
	return Result{OK: true, Cert: certInfo(sess.leaf)}, nil
}
