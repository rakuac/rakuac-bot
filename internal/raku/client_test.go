package raku

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientSendsKeyAndActor(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer raku_test" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("headers: %v", r.Header)
		}
		if r.URL.Path != "/api/v1/enterprise/members/123456789012345678/remove" {
			t.Errorf("path: %s", r.URL.Path)
		}
		json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{"status":"ok"}`))
	}))
	defer srv.Close()
	c := New(srv.URL+"/api/v1/", "raku_test")
	if err := c.RemoveMember(context.Background(), "123456789012345678", "999999999999999999"); err != nil {
		t.Fatal(err)
	}
	if got["actor"] != "999999999999999999" {
		t.Fatalf("body: %v", got)
	}
}

func TestClientErrorCode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`{"error":"enterprise_manager_only"}`))
	}))
	defer srv.Close()
	err := New(srv.URL, "raku_x").AddMember(context.Background(), "1", "member", "2")
	var e *Error
	if !errors.As(err, &e) || e.Status != 403 || e.Code != "enterprise_manager_only" {
		t.Fatalf("error: %v", err)
	}
}

func TestSyncSendsEmptyListNotNull(t *testing.T) {
	var raw map[string]json.RawMessage
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&raw)
		w.Write([]byte(`{"added":[],"removed":["1"],"skipped":[]}`))
	}))
	defer srv.Close()
	res, err := New(srv.URL, "raku_x").SyncRole(context.Background(), "g", "r", nil)
	if err != nil || len(res.Removed) != 1 {
		t.Fatalf("sync: %v %+v", err, res)
	}
	// an empty list means "nobody has the role"; null would mean "no full list" to the API
	if string(raw["members"]) != "[]" {
		t.Fatalf("members: %s", raw["members"])
	}
}
