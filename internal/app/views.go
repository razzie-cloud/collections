package app

import (
	"github.com/razzie-cloud/collections/internal/store"
	"net/http"
)

func (a *Server) relationalWrite(w http.ResponseWriter, r *http.Request) {
	var in store.ViewInput
	if e := decode(r, &in); e != nil {
		a.failure(w, r, e)
		return
	}
	v, e := a.store.WriteRelational(r.Context(), user(r).ID, r.PathValue("vid"), in, r.Method == "DELETE")
	if e != nil {
		a.failure(w, r, e)
		return
	}
	reply(w, 200, v)
}
func (a *Server) relationalQuery(w http.ResponseWriter, r *http.Request) {
	var in struct {
		store.ViewInput
		Cursor string `json:"cursor"`
		Format string `json:"format"`
	}
	if e := decode(r, &in); e != nil {
		a.failure(w, r, e)
		return
	}
	if r.URL.Path == "/views/export" {
		out := &download{ResponseWriter: w, format: in.Format}
		if e := a.store.ExportRelational(r.Context(), user(r).ID, in.ViewInput, in.Format, out); e != nil {
			if out.started {
				panic(http.ErrAbortHandler)
			}
			a.failure(w, r, e)
		}
		return
	}
	p, e := a.store.QueryRelational(r.Context(), user(r).ID, in.ViewInput, in.Cursor)
	if e != nil {
		a.failure(w, r, e)
		return
	}
	reply(w, 200, p)
}
