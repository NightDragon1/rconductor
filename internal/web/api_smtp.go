// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"net/http"

	"github.com/NightDragon1/rconductor/internal/api"
	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/mail"
)

func toAPISMTP(v mail.View) api.SMTPSettings {
	trust := api.SMTPTrust(v.Trust)
	out := api.SMTPSettings{Host: v.Host, Port: v.Port, Encryption: api.SMTPSettingsEncryption(v.Encryption),
		Username: v.Username, PasswordSet: v.PasswordSet, PasswordState: api.SMTPSettingsPasswordState(v.PasswordState),
		From: v.From, Trust: &trust, Ca: toAPICert(v.CA), Version: versionString(v.Version)}
	if v.Pin != "" {
		out.PinSha256 = &v.Pin
	}
	return out
}

func toAPICert(c *mail.CertInfo) *api.CertInfo {
	if c == nil {
		return nil
	}
	return &api.CertInfo{Subject: c.Subject, Issuer: c.Issuer, Sha256: c.SHA256, NotAfter: c.NotAfter}
}

func toAPITestResult(r mail.Result) api.SMTPTestResult {
	out := api.SMTPTestResult{Ok: r.OK, Cert: toAPICert(r.Cert)}
	if r.Category != "" {
		c := api.SMTPTestResultCategory(r.Category)
		out.Category = &c
	}
	if r.Port != 0 {
		out.Port = &r.Port
	}
	return out
}

func mailError(err error) error {
	if errors.Is(err, mail.ErrRateLimited) {
		return &problem{status: http.StatusTooManyRequests, reason: api.ReasonCodeRateLimited, retryAfter: 60}
	}
	return adminError(err)
}

// GetSMTPSettings shows the SMTP setup without the password (NFR-017).
func (s *apiServer) GetSMTPSettings(ctx context.Context, _ api.GetSMTPSettingsRequestObject) (api.GetSMTPSettingsResponseObject, error) {
	if s.mail == nil {
		return nil, errors.New("mail not configured")
	}
	v, err := s.mail.Get(ctx, adminRequest(ctx))
	if err != nil {
		return nil, mailError(err)
	}
	return api.GetSMTPSettings200JSONResponse(toAPISMTP(v)), nil
}

// UpdateSMTPSettings changes the SMTP setup with If-Match (NFR-017).
func (s *apiServer) UpdateSMTPSettings(ctx context.Context, req api.UpdateSMTPSettingsRequestObject) (api.UpdateSMTPSettingsResponseObject, error) {
	if s.mail == nil {
		return nil, errors.New("mail not configured")
	}
	if req.Body == nil {
		return nil, &problem{status: http.StatusBadRequest, reason: api.ReasonCodeInvalid, code: "request.body_required", detail: "body required"}
	}
	b := req.Body
	in := mail.Input{Host: b.Host, Port: b.Port, Username: b.Username, From: b.From, Pin: b.PinSha256}
	if b.Trust != nil {
		t := string(*b.Trust)
		in.Trust = &t
	}
	if b.Encryption != nil {
		e := string(*b.Encryption)
		in.Encryption = &e
	}
	if b.Password != nil {
		pw := logging.Secret(*b.Password)
		in.Password = &pw
	}
	v, err := s.mail.Update(ctx, adminRequest(ctx), in, ifMatch(req.Params.IfMatch))
	if err != nil {
		return nil, mailError(err)
	}
	return api.UpdateSMTPSettings200JSONResponse(toAPISMTP(v)), nil
}

// TestSMTP sends the fixed test mail; a failure names only its category
// (NFR-017).
func (s *apiServer) TestSMTP(ctx context.Context, req api.TestSMTPRequestObject) (api.TestSMTPResponseObject, error) {
	if s.mail == nil {
		return nil, errors.New("mail not configured")
	}
	if req.Body == nil {
		return nil, &problem{status: http.StatusBadRequest, reason: api.ReasonCodeInvalid, code: "request.body_required", detail: "body required"}
	}
	r, err := s.mail.Test(ctx, adminRequest(ctx), req.Body.To)
	if err != nil {
		return nil, mailError(err)
	}
	return api.TestSMTP200JSONResponse(toAPITestResult(r)), nil
}

// SetSMTPCA stores or removes the root CA of trust ca (D-210, D-217).
func (s *apiServer) SetSMTPCA(ctx context.Context, req api.SetSMTPCARequestObject) (api.SetSMTPCAResponseObject, error) {
	if s.mail == nil {
		return nil, errors.New("mail not configured")
	}
	if req.Body == nil {
		return nil, &problem{status: http.StatusBadRequest, reason: api.ReasonCodeInvalid, code: "request.body_required", detail: "body required"}
	}
	v, err := s.mail.SetCA(ctx, adminRequest(ctx), req.Body.Pem, req.Body.Sha256)
	if err != nil {
		return nil, mailError(err)
	}
	return api.SetSMTPCA200JSONResponse(toAPISMTP(v)), nil
}

// FetchSMTPCA reads a root CA from an https URL and stores nothing (D-217).
func (s *apiServer) FetchSMTPCA(ctx context.Context, req api.FetchSMTPCARequestObject) (api.FetchSMTPCAResponseObject, error) {
	if s.mail == nil {
		return nil, errors.New("mail not configured")
	}
	if req.Body == nil {
		return nil, &problem{status: http.StatusBadRequest, reason: api.ReasonCodeInvalid, code: "request.body_required", detail: "body required"}
	}
	f, err := s.mail.FetchCA(ctx, adminRequest(ctx), req.Body.Url)
	if err != nil {
		return nil, mailError(err)
	}
	return api.FetchSMTPCA200JSONResponse{Pem: f.PEM, Cert: *toAPICert(&f.Cert)}, nil
}

// ProbeSMTP shows the certificate of the saved setup and sends nothing
// (D-217).
func (s *apiServer) ProbeSMTP(ctx context.Context, _ api.ProbeSMTPRequestObject) (api.ProbeSMTPResponseObject, error) {
	if s.mail == nil {
		return nil, errors.New("mail not configured")
	}
	r, err := s.mail.Probe(ctx, adminRequest(ctx))
	if err != nil {
		return nil, mailError(err)
	}
	return api.ProbeSMTP200JSONResponse(toAPITestResult(r)), nil
}
