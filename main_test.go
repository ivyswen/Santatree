package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testApp(t *testing.T) http.Handler {
	t.Helper()
	a, err := newApp(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	return a.routes()
}

func doJSON(t *testing.T, h http.Handler, method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func createTree(t *testing.T, h http.Handler) (id, token string) {
	t.Helper()
	rec := doJSON(t, h, "POST", "/api/trees", `{"name":"小明"}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create tree: %d %s", rec.Code, rec.Body)
	}
	var resp struct {
		ID         string `json:"id"`
		OwnerToken string `json:"ownerToken"`
		SharePath  string `json:"sharePath"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.ID) != 8 || resp.OwnerToken == "" || resp.SharePath != "/t/"+resp.ID {
		t.Fatalf("bad create resp: %+v", resp)
	}
	return resp.ID, resp.OwnerToken
}

func TestCreateAndGetTree(t *testing.T) {
	h := testApp(t)
	id, _ := createTree(t, h)
	rec := doJSON(t, h, "GET", "/api/trees/"+id, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get tree: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "ownerHash") || strings.Contains(rec.Body.String(), "OwnerHash") {
		t.Fatalf("owner hash leaked: %s", rec.Body)
	}
	var tree struct {
		Name      string `json:"name"`
		Ornaments []any  `json:"ornaments"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &tree); err != nil {
		t.Fatal(err)
	}
	if tree.Name != "小明" || len(tree.Ornaments) != 0 {
		t.Fatalf("bad tree: %+v", tree)
	}
}

func TestCreateTreeValidation(t *testing.T) {
	h := testApp(t)
	for _, body := range []string{`{"name":""}`, `{"name":"   "}`, `{"name":"` + strings.Repeat("长", 21) + `"}`, `not json`} {
		rec := doJSON(t, h, "POST", "/api/trees", body, nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %q: got %d want 400", body, rec.Code)
		}
	}
}

func addOrnament(t *testing.T, h http.Handler, treeID string, fields map[string]string, photo []byte) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = w.WriteField(k, v)
	}
	if photo != nil {
		fw, err := w.CreateFormFile("photo", "photo.jpg")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write(photo)
	}
	_ = w.Close()
	req := httptest.NewRequest("POST", "/api/trees/"+treeID+"/ornaments", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestOrnamentTextAndPhotoAndOwnerDelete(t *testing.T) {
	h := testApp(t)
	id, token := createTree(t, h)

	// photo is mandatory, like the original
	rec := addOrnament(t, h, id, map[string]string{"author": "朋友", "message": "圣诞快乐"}, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("text-only ornament: %d want 400", rec.Code)
	}

	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	for y := 0; y < 30; y++ {
		for x := 0; x < 40; x++ {
			img.Set(x, y, color.RGBA{200, 40, 40, 255})
		}
	}
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, img, nil); err != nil {
		t.Fatal(err)
	}
	rec = addOrnament(t, h, id, map[string]string{"author": "朋友2", "message": "圣诞快乐", "visibility": "public"}, jpg.Bytes())
	if rec.Code != http.StatusCreated {
		t.Fatalf("add photo ornament: %d %s", rec.Code, rec.Body)
	}
	var orn struct {
		ID    string `json:"id"`
		Photo string `json:"photo"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &orn); err != nil {
		t.Fatal(err)
	}
	if orn.Photo == "" || !strings.HasPrefix(orn.Photo, "/uploads/") {
		t.Fatalf("bad photo path: %+v", orn)
	}
	// photo is served
	req := httptest.NewRequest("GET", orn.Photo, nil)
	prec := httptest.NewRecorder()
	h.ServeHTTP(prec, req)
	if prec.Code != http.StatusOK || prec.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("serve photo: %d %s", prec.Code, prec.Header().Get("Content-Type"))
	}

	// delete without token -> 403; with token -> 204
	rec = doJSON(t, h, "DELETE", "/api/trees/"+id+"/ornaments/"+orn.ID, "", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("delete without token: %d want 403", rec.Code)
	}
	rec = doJSON(t, h, "DELETE", "/api/trees/"+id+"/ornaments/"+orn.ID, "", map[string]string{"X-Owner-Token": token})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete with token: %d %s", rec.Code, rec.Body)
	}
	// photo gone
	req = httptest.NewRequest("GET", orn.Photo, nil)
	prec = httptest.NewRecorder()
	h.ServeHTTP(prec, req)
	if prec.Code != http.StatusNotFound {
		t.Fatalf("photo after delete: %d want 404", prec.Code)
	}
}

func TestOrnamentValidation(t *testing.T) {
	h := testApp(t)
	id, _ := createTree(t, h)
	// no photo
	rec := addOrnament(t, h, id, map[string]string{"author": "a", "message": "hi"}, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("no-photo ornament: %d want 400", rec.Code)
	}
	// bad visibility
	rec = addOrnament(t, h, id, map[string]string{"author": "a", "message": "hi", "visibility": "everyone"}, []byte("x"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad visibility: %d want 400", rec.Code)
	}
	// fake photo
	rec = addOrnament(t, h, id, map[string]string{"author": "a", "message": "hi"}, []byte("not an image"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("fake photo: %d want 400", rec.Code)
	}
	// missing tree
	rec = addOrnament(t, h, "nope1234", map[string]string{"author": "a", "message": "hi"}, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing tree: %d want 404", rec.Code)
	}
}

func TestPagesServed(t *testing.T) {
	h := testApp(t)
	for _, path := range []string{"/", "/t/abcdefgh", "/healthz"} {
		req := httptest.NewRequest("GET", path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d", path, rec.Code)
		}
	}
}

func TestVisibilityFiltering(t *testing.T) {
	h := testApp(t)
	id, token := createTree(t, h)
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, img, nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ vis, msg string }{
		{"whisper", "悄悄话内容"},
		{"christmas", "圣诞解锁内容"},
		{"public", "公开内容"},
	} {
		rec := addOrnament(t, h, id, map[string]string{
			"author": "朋友", "message": tc.msg, "visibility": tc.vis,
		}, jpg.Bytes())
		if rec.Code != http.StatusCreated {
			t.Fatalf("add %s: %d %s", tc.vis, rec.Code, rec.Body)
		}
	}
	get := func(headers map[string]string) string {
		rec := doJSON(t, h, "GET", "/api/trees/"+id, "", headers)
		if rec.Code != http.StatusOK {
			t.Fatalf("get: %d", rec.Code)
		}
		return rec.Body.String()
	}
	guest := get(nil)
	if strings.Contains(guest, "悄悄话内容") || strings.Contains(guest, "圣诞解锁内容") {
		t.Fatalf("guest saw locked message: %s", guest)
	}
	if !strings.Contains(guest, "公开内容") {
		t.Fatalf("guest missing public message: %s", guest)
	}
	owner := get(map[string]string{"X-Owner-Token": token})
	if !strings.Contains(owner, "悄悄话内容") {
		t.Fatalf("owner missing whisper: %s", owner)
	}
	if strings.Contains(owner, "圣诞解锁内容") {
		t.Fatalf("owner saw christmas message before unlock: %s", owner)
	}
}
