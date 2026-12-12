// Santatree clone: plant a Christmas tree, share the link,
// friends hang photos and whispered messages on it.
//
// State (registered): everything lives under DATA_DIR —
//
//	db.json       trees + ornaments (owner tokens stored as SHA-256 hashes)
//	uploads/      re-encoded ornament photos (<random>.jpg)
//
// Back up DATA_DIR as a whole; restore by pointing DATA_DIR at the copy.
package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"log"
	"math"
	mrand "math/rand/v2"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

//go:embed web/index.html
var webFS embed.FS

const (
	maxNameRunes    = 20
	maxAuthorRunes  = 20
	maxMessageRunes = 200
	maxOrnaments    = 300
	maxPhotoBytes   = 8 << 20 // 8 MiB upload cap
	maxPhotoDim     = 1600    // stored photos are downscaled to this edge
)

// Visibility values, matching the original site's three choices.
const (
	VisibilityWhisper   = "whisper"   // 悄悄话: only the tree owner sees the message
	VisibilityChristmas = "christmas" // 留到圣诞: unlocks Dec 25 00:00 (UTC+8), nobody before
	VisibilityPublic    = "public"    // 公开: everyone sees the message
)

type Ornament struct {
	ID         string    `json:"id"`
	Author     string    `json:"author"`
	Message    string    `json:"message"`
	Visibility string    `json:"visibility"`
	UnlockAt   time.Time `json:"unlockAt,omitempty"` // christmas visibility only
	Photo      string    `json:"photo,omitempty"`    // /uploads/<file>.jpg
	X          float64   `json:"x"`                  // % within tree area
	Y          float64   `json:"y"`
	Color      int       `json:"color"` // bauble palette index
	CreatedAt  time.Time `json:"createdAt"`
	// Locked is set only on API responses when the message is withheld
	// from this viewer; it is never persisted as true.
	Locked bool `json:"locked,omitempty"`
}

type Tree struct {
	ID        string      `json:"id"`
	Name      string      `json:"name"`
	OwnerHash string      `json:"ownerHash"`
	CreatedAt time.Time   `json:"createdAt"`
	Ornaments []*Ornament `json:"ornaments"`
}

type db struct {
	Trees map[string]*Tree `json:"trees"`
}

type app struct {
	dataDir    string
	uploadsDir string
	trustProxy bool

	mu   sync.Mutex
	data db

	rlMu   sync.Mutex
	limits map[string][]time.Time // ip+action -> recent hit times
}

func newApp(dataDir string, trustProxy bool) (*app, error) {
	a := &app{
		dataDir:    dataDir,
		uploadsDir: filepath.Join(dataDir, "uploads"),
		trustProxy: trustProxy,
		data:       db{Trees: map[string]*Tree{}},
		limits:     map[string][]time.Time{},
	}
	if err := os.MkdirAll(a.uploadsDir, 0o755); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, "db.json"))
	if err == nil {
		if err := json.Unmarshal(raw, &a.data); err != nil {
			return nil, fmt.Errorf("db.json corrupt: %w", err)
		}
		if a.data.Trees == nil {
			a.data.Trees = map[string]*Tree{}
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	return a, nil
}

// saveLocked persists db.json atomically. Caller holds a.mu.
func (a *app) saveLocked() error {
	raw, err := json.Marshal(a.data)
	if err != nil {
		return err
	}
	tmp := filepath.Join(a.dataDir, "db.json.tmp")
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(a.dataDir, "db.json"))
}

func (a *app) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", a.serveIndex)
	mux.HandleFunc("GET /t/{id}", a.serveIndex)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("POST /api/trees", a.createTree)
	mux.HandleFunc("GET /api/trees/{id}", a.getTree)
	mux.HandleFunc("DELETE /api/trees/{id}", a.deleteTree)
	mux.HandleFunc("POST /api/trees/{id}/ornaments", a.addOrnament)
	mux.HandleFunc("DELETE /api/trees/{id}/ornaments/{oid}", a.deleteOrnament)
	mux.HandleFunc("GET /uploads/{file}", a.serveUpload)
	return securityHeaders(mux)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		next.ServeHTTP(w, r)
	})
}

func (a *app) serveIndex(w http.ResponseWriter, r *http.Request) {
	raw, err := webFS.ReadFile("web/index.html")
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(raw)
}

var uploadNameRe = regexp.MustCompile(`^[a-f0-9]{32}\.jpg$`)

func (a *app) serveUpload(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if !uploadNameRe.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeFile(w, r, filepath.Join(a.uploadsDir, name))
}

// ---- helpers ----

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

const idAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"

func randomID(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	for i, v := range b {
		b[i] = idAlphabet[int(v)%len(idAlphabet)]
	}
	return string(b)
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (t *Tree) isOwner(token string) bool {
	if token == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(hashToken(token)), []byte(t.OwnerHash)) == 1
}

func cleanText(s string, maxRunes int) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > maxRunes {
		return "", false
	}
	return s, true
}

func (a *app) clientIP(r *http.Request) string {
	if a.trustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			return strings.TrimSpace(strings.Split(xff, ",")[0])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// allow reports whether ip may perform action again (limit per hour).
func (a *app) allow(r *http.Request, action string, limit int) bool {
	key := a.clientIP(r) + "|" + action
	now := time.Now()
	a.rlMu.Lock()
	defer a.rlMu.Unlock()
	hits := a.limits[key][:0]
	for _, t := range a.limits[key] {
		if now.Sub(t) < time.Hour {
			hits = append(hits, t)
		}
	}
	if len(hits) >= limit {
		a.limits[key] = hits
		return false
	}
	a.limits[key] = append(hits, now)
	return true
}

// forViewer returns a copy with the message withheld when this viewer
// may not see it yet (whisper for non-owners, christmas before unlock).
func (o *Ornament) forViewer(isOwner bool, now time.Time) *Ornament {
	cp := *o
	switch o.Visibility {
	case VisibilityWhisper:
		if !isOwner {
			cp.Message = ""
			cp.Locked = true
		}
	case VisibilityChristmas:
		if now.Before(o.UnlockAt) {
			cp.Message = ""
			cp.Locked = true
		}
	}
	return &cp
}

// nextChristmasUnlock is the next Dec 25 00:00 (UTC+8) after now.
func nextChristmasUnlock(now time.Time) time.Time {
	loc := time.FixedZone("CST", 8*3600)
	local := now.In(loc)
	unlock := time.Date(local.Year(), time.December, 25, 0, 0, 0, 0, loc)
	if !now.Before(unlock) {
		unlock = time.Date(local.Year()+1, time.December, 25, 0, 0, 0, 0, loc)
	}
	return unlock.UTC()
}

// ---- API ----

func (a *app) createTree(w http.ResponseWriter, r *http.Request) {
	if !a.allow(r, "create", 20) {
		writeErr(w, http.StatusTooManyRequests, "种得太快啦，稍后再试")
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	if err := dec.Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式不对")
		return
	}
	name, ok := cleanText(req.Name, maxNameRunes)
	if !ok {
		writeErr(w, http.StatusBadRequest, "名字要在 1–20 个字之间")
		return
	}
	token := randomHex(16)
	tree := &Tree{
		ID:        randomID(8),
		Name:      name,
		OwnerHash: hashToken(token),
		CreatedAt: time.Now().UTC(),
		Ornaments: []*Ornament{},
	}
	a.mu.Lock()
	for a.data.Trees[tree.ID] != nil {
		tree.ID = randomID(8)
	}
	a.data.Trees[tree.ID] = tree
	err := a.saveLocked()
	a.mu.Unlock()
	if err != nil {
		log.Printf("save: %v", err)
		writeErr(w, http.StatusInternalServerError, "保存失败")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":         tree.ID,
		"name":       tree.Name,
		"ownerToken": token,
		"sharePath":  "/t/" + tree.ID,
	})
}

type treeView struct {
	ID        string      `json:"id"`
	Name      string      `json:"name"`
	CreatedAt time.Time   `json:"createdAt"`
	IsOwner   bool        `json:"isOwner"`
	Ornaments []*Ornament `json:"ornaments"`
}

func (a *app) getTree(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	tree := a.data.Trees[r.PathValue("id")]
	var view *treeView
	if tree != nil {
		isOwner := tree.isOwner(r.Header.Get("X-Owner-Token"))
		orns := make([]*Ornament, 0, len(tree.Ornaments))
		for _, o := range tree.Ornaments {
			orns = append(orns, o.forViewer(isOwner, time.Now()))
		}
		view = &treeView{
			ID: tree.ID, Name: tree.Name, CreatedAt: tree.CreatedAt,
			IsOwner: isOwner, Ornaments: orns,
		}
	}
	a.mu.Unlock()
	if view == nil {
		writeErr(w, http.StatusNotFound, "这棵树不存在")
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (a *app) deleteTree(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	tree := a.data.Trees[r.PathValue("id")]
	if tree == nil {
		writeErr(w, http.StatusNotFound, "这棵树不存在")
		return
	}
	if !tree.isOwner(r.Header.Get("X-Owner-Token")) {
		writeErr(w, http.StatusForbidden, "只有树的主人能删除")
		return
	}
	for _, o := range tree.Ornaments {
		a.removePhoto(o)
	}
	delete(a.data.Trees, tree.ID)
	if err := a.saveLocked(); err != nil {
		log.Printf("save: %v", err)
		writeErr(w, http.StatusInternalServerError, "保存失败")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *app) removePhoto(o *Ornament) {
	if o.Photo != "" {
		_ = os.Remove(filepath.Join(a.uploadsDir, filepath.Base(o.Photo)))
	}
}

// ornamentPos picks a spot inside the tree triangle (x,y in % of tree box).
func ornamentPos(existing int) (float64, float64) {
	// Golden-angle spiral keeps early ornaments spread out, then jitter.
	angle := float64(existing) * 2.399963
	radius := 8 + 34*math.Sqrt(float64(existing+1)/40)
	if radius > 42 {
		radius = 42
	}
	y := 52 + radius*math.Sin(angle)*0.92
	if y < 14 {
		y = 14 + mrand.Float64()*8
	}
	if y > 92 {
		y = 84 + mrand.Float64()*8
	}
	// Tree narrows toward the top: allowed half-width grows with y.
	half := 6 + (y-10)*0.42
	x := 50 + radius*math.Cos(angle)*0.8
	if x < 50-half {
		x = 50 - half + mrand.Float64()*6
	}
	if x > 50+half {
		x = 50 + half - mrand.Float64()*6
	}
	return x, y
}

func (a *app) addOrnament(w http.ResponseWriter, r *http.Request) {
	if !a.allow(r, "ornament", 60) {
		writeErr(w, http.StatusTooManyRequests, "挂得太快啦，稍后再试")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPhotoBytes+(1<<20))
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "表单格式不对或文件太大")
		return
	}
	author, ok := cleanText(r.FormValue("author"), maxAuthorRunes)
	if !ok {
		writeErr(w, http.StatusBadRequest, "名字要在 1–20 个字之间")
		return
	}
	message, ok := cleanText(r.FormValue("message"), maxMessageRunes)
	if !ok {
		writeErr(w, http.StatusBadRequest, "留言要在 1–200 个字之间")
		return
	}
	visibility := r.FormValue("visibility")
	if visibility == "" {
		visibility = VisibilityWhisper
	}
	if visibility != VisibilityWhisper && visibility != VisibilityChristmas && visibility != VisibilityPublic {
		writeErr(w, http.StatusBadRequest, "可见范围不对")
		return
	}

	a.mu.Lock()
	_, treeExists := a.data.Trees[r.PathValue("id")]
	a.mu.Unlock()
	if !treeExists {
		writeErr(w, http.StatusNotFound, "这棵树不存在")
		return
	}

	// Like the original: a photo is mandatory, it becomes the bauble.
	file, _, err := r.FormFile("photo")
	if err == http.ErrMissingFile {
		writeErr(w, http.StatusBadRequest, "先选一张照片吧 📷")
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, "照片上传失败")
		return
	}
	defer file.Close()
	photoName, err := a.storePhoto(file)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "照片读不出来，换一张试试")
		return
	}
	photoPath := "/uploads/" + photoName

	a.mu.Lock()
	tree := a.data.Trees[r.PathValue("id")]
	if tree == nil {
		a.mu.Unlock()
		if photoPath != "" {
			_ = os.Remove(filepath.Join(a.uploadsDir, filepath.Base(photoPath)))
		}
		writeErr(w, http.StatusNotFound, "这棵树不存在")
		return
	}
	if len(tree.Ornaments) >= maxOrnaments {
		a.mu.Unlock()
		if photoPath != "" {
			_ = os.Remove(filepath.Join(a.uploadsDir, filepath.Base(photoPath)))
		}
		writeErr(w, http.StatusConflict, "这棵树已经挂满啦")
		return
	}
	x, y := ornamentPos(len(tree.Ornaments))
	orn := &Ornament{
		ID: randomID(10), Author: author, Message: message, Visibility: visibility,
		Photo: photoPath, X: x, Y: y, Color: mrand.IntN(6), CreatedAt: time.Now().UTC(),
	}
	if visibility == VisibilityChristmas {
		orn.UnlockAt = nextChristmasUnlock(time.Now())
	}
	tree.Ornaments = append(tree.Ornaments, orn)
	err = a.saveLocked()
	a.mu.Unlock()
	if err != nil {
		log.Printf("save: %v", err)
		writeErr(w, http.StatusInternalServerError, "保存失败")
		return
	}
	writeJSON(w, http.StatusCreated, orn)
}

func (a *app) deleteOrnament(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	tree := a.data.Trees[r.PathValue("id")]
	if tree == nil {
		writeErr(w, http.StatusNotFound, "这棵树不存在")
		return
	}
	if !tree.isOwner(r.Header.Get("X-Owner-Token")) {
		writeErr(w, http.StatusForbidden, "只有树的主人能摘下装饰")
		return
	}
	oid := r.PathValue("oid")
	for i, o := range tree.Ornaments {
		if o.ID == oid {
			a.removePhoto(o)
			tree.Ornaments = append(tree.Ornaments[:i], tree.Ornaments[i+1:]...)
			if err := a.saveLocked(); err != nil {
				log.Printf("save: %v", err)
				writeErr(w, http.StatusInternalServerError, "保存失败")
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	writeErr(w, http.StatusNotFound, "这个装饰不存在")
}

// storePhoto decodes an uploaded image, downscales it, strips metadata by
// re-encoding as JPEG, and stores it under a random name.
func (a *app) storePhoto(file io.Reader) (string, error) {
	raw, err := io.ReadAll(io.LimitReader(file, maxPhotoBytes+1))
	if err != nil {
		return "", err
	}
	if len(raw) > maxPhotoBytes {
		return "", fmt.Errorf("photo too large")
	}
	img, format, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	if format != "jpeg" && format != "png" && format != "gif" {
		return "", fmt.Errorf("unsupported format %s", format)
	}
	img = downscale(img, maxPhotoDim)
	// Flatten onto white so transparent PNGs don't turn black.
	b := img.Bounds()
	flat := image.NewRGBA(b)
	draw.Draw(flat, b, &image.Uniform{color.White}, image.Point{}, draw.Src)
	draw.Draw(flat, b, img, b.Min, draw.Over)

	name := randomHex(16) + ".jpg"
	f, err := os.Create(filepath.Join(a.uploadsDir, name))
	if err != nil {
		return "", err
	}
	defer f.Close()
	if err := jpeg.Encode(f, flat, &jpeg.Options{Quality: 85}); err != nil {
		return "", err
	}
	return name, nil
}

// downscale shrinks img so its longest edge is at most maxDim (bilinear).
func downscale(img image.Image, maxDim int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxDim && h <= maxDim {
		return img
	}
	scale := float64(maxDim) / math.Max(float64(w), float64(h))
	nw := int(math.Max(1, math.Round(float64(w)*scale)))
	nh := int(math.Max(1, math.Round(float64(h)*scale)))
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		sy := (float64(y)+0.5)/scale - 0.5
		y0 := int(math.Floor(sy))
		fy := sy - float64(y0)
		for x := 0; x < nw; x++ {
			sx := (float64(x)+0.5)/scale - 0.5
			x0 := int(math.Floor(sx))
			fx := sx - float64(x0)
			dst.Set(x, y, bilinear(img, b, x0, y0, fx, fy))
		}
	}
	return dst
}

func bilinear(img image.Image, b image.Rectangle, x0, y0 int, fx, fy float64) color.Color {
	clamp := func(v, lo, hi int) int {
		if v < lo {
			return lo
		}
		if v > hi {
			return hi
		}
		return v
	}
	var r, g, bl, al float64
	for dy := 0; dy <= 1; dy++ {
		for dx := 0; dx <= 1; dx++ {
			weight := (1 - math.Abs(fx-float64(dx))) * (1 - math.Abs(fy-float64(dy)))
			px := clamp(b.Min.X+x0+dx, b.Min.X, b.Max.X-1)
			py := clamp(b.Min.Y+y0+dy, b.Min.Y, b.Max.Y-1)
			cr, cg, cb, ca := img.At(px, py).RGBA()
			r += float64(cr>>8) * weight
			g += float64(cg>>8) * weight
			bl += float64(cb>>8) * weight
			al += float64(ca>>8) * weight
		}
	}
	return color.RGBA{uint8(r), uint8(g), uint8(bl), uint8(al)}
}

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	dataDir := os.Getenv("DATA_DIR")
	if dataDir == "" {
		dataDir = "./data"
	}
	a, err := newApp(dataDir, os.Getenv("TRUST_PROXY") == "1")
	if err != nil {
		log.Fatalf("init: %v", err)
	}
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           a.routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("santatree listening on :%s (data: %s)", port, dataDir)
	log.Fatal(srv.ListenAndServe())
}
