package api

import (
	"net/http"
	"time"

	"github.com/denisqq/agent-camp/camp-server/camp"
	"github.com/go-chi/chi/v5"
)

func (a *API) connectionService() *camp.ConnectionService {
	if a.Registrations == nil {
		return nil
	}
	claims, ok := a.Registrations.Identities.(camp.ConnectionStore)
	if !ok {
		return nil
	}
	return &camp.ConnectionService{Registrations: a.Registrations, Claims: claims}
}
func (a *API) connectDevice(w http.ResponseWriter, r *http.Request) {
	svc := a.connectionService()
	if svc == nil {
		reply(w, nil, camp.ErrNotFound)
		return
	}
	var req camp.ConnectionRequest
	if err := decode(w, r, &req); err != nil {
		reply(w, nil, err)
		return
	}
	var p *camp.Principal
	if r.Header.Get("Authorization") != "" {
		principal, err := a.Sessions.Broker.Auth.Authenticate(r.Context(), bearerToken(r))
		if err != nil {
			reply(w, nil, camp.ErrDenied)
			return
		}
		p = &principal
	}
	result, err := svc.Connect(r.Context(), p, req)
	reply(w, result, err)
}
func (a *API) createInvitation(w http.ResponseWriter, r *http.Request) {
	svc := a.connectionService()
	if svc == nil {
		reply(w, nil, camp.ErrNotFound)
		return
	}
	p, err := principal(r.Context())
	if err != nil {
		reply(w, nil, err)
		return
	}
	var req struct {
		TTLSeconds int64 `json:"ttl_seconds,omitempty"`
	}
	if err = decode(w, r, &req); err != nil {
		reply(w, nil, err)
		return
	}
	if req.TTLSeconds < 0 || req.TTLSeconds > 86400 {
		reply(w, nil, camp.ErrInvalid)
		return
	}
	inv, code, err := svc.CreateInvitation(r.Context(), p, time.Duration(req.TTLSeconds)*time.Second)
	if err != nil {
		reply(w, nil, err)
		return
	}
	reply(w, map[string]any{"id": inv.ID, "code": code, "expires": inv.Expires}, nil)
}
func (a *API) revokeInvitation(w http.ResponseWriter, r *http.Request) {
	svc := a.connectionService()
	if svc == nil {
		reply(w, nil, camp.ErrNotFound)
		return
	}
	p, err := principal(r.Context())
	if err == nil {
		err = svc.RevokeInvitation(r.Context(), p, chi.URLParam(r, "id"))
	}
	reply(w, map[string]bool{"revoked": err == nil}, err)
}
