package api

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/daprior/foldstow/internal/auth"
	"github.com/daprior/foldstow/internal/source"
)

const offsetCT = "application/offset+octet-stream"

// patchChunk sends one chunk; extra headers may follow.
func (c *client) patchChunk(id string, offset int64, data []byte, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("PATCH", "/api/uploads/"+id, bytes.NewReader(data))
	req.ContentLength = int64(len(data))
	return c.send(req, append([]string{"Content-Type", offsetCT, "Upload-Offset", strconv.FormatInt(offset, 10)}, hdr...)...)
}

// send performs a prepared request with the client's auth attached.
func (c *client) send(req *http.Request, hdr ...string) *httptest.ResponseRecorder {
	req.RemoteAddr = testPeer
	if c.peer != "" {
		req.RemoteAddr = c.peer
	}
	if c.cookie != nil {
		req.AddCookie(c.cookie)
	}
	if c.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearer)
	}
	if c.csrf && c.bearer == "" {
		req.Header.Set(auth.ClientHeader, auth.ClientValue)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	c.env.h.ServeHTTP(rec, req)
	return rec
}

func randomBytes(t *testing.T, n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}

func sha(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func createUpload(c *client, body string) (map[string]any, string) {
	m := c.expect(c.do("POST", "/api/uploads", body), 201, "")
	return m, m["id"].(string)
}

func TestUploadFlow(t *testing.T) {
	e := newAuthEnv(t)
	admin := setupAdmin(e)
	data := randomBytes(t, 2*1024*1024+777) // 3 chunks of 1 MiB + remainder
	chunk := 1024 * 1024

	m, id := createUpload(admin, `{"sourceId":"demo","path":"Videos/clip.bin","size":`+strconv.Itoa(len(data))+`,"modified":"2024-05-06T07:08:09Z"}`)
	if m["offset"].(float64) != 0 || m["size"].(float64) != float64(len(data)) || m["chunkSize"].(float64) != 8388608 ||
		m["path"] != "Videos/clip.bin" || m["sourceId"] != "demo" || m["expiresAt"] == nil || m["overwrite"] != false {
		t.Errorf("created = %v", m)
	}
	if !auth.ValidUploadID(id) {
		t.Fatalf("id = %q", id)
	}
	// Parent folder was created, part file exists in the hidden folder.
	if fi, err := os.Stat(filepath.Join(e.root, "Videos")); err != nil || !fi.IsDir() {
		t.Error("parent folder not created")
	}
	if _, err := os.Stat(filepath.Join(e.root, ".foldstow-uploads", id+".part")); err != nil {
		t.Error("part file missing")
	}

	// HEAD and GET report the offset.
	rec := admin.do("HEAD", "/api/uploads/"+id, "")
	if rec.Code != 200 || rec.Header().Get("Upload-Offset") != "0" || rec.Header().Get("Upload-Length") != strconv.Itoa(len(data)) || rec.Body.Len() != 0 {
		t.Errorf("HEAD: %d %v body=%d", rec.Code, rec.Header(), rec.Body.Len())
	}
	m = admin.expect(admin.do("GET", "/api/uploads/"+id, ""), 200, "")
	if m["offset"].(float64) != 0 {
		t.Errorf("GET = %v", m)
	}
	m = admin.expect(admin.do("GET", "/api/uploads", ""), 200, "")
	if l := m["uploads"].([]any); len(l) != 1 || l[0].(map[string]any)["id"] != id {
		t.Errorf("list = %v", m)
	}

	// Chunks.
	var off int64
	for off < int64(len(data)) {
		end := min(off+int64(chunk), int64(len(data)))
		rec := admin.patchChunk(id, off, data[off:end])
		off = end
		if off < int64(len(data)) {
			if rec.Code != 204 || rec.Header().Get("Upload-Offset") != strconv.FormatInt(off, 10) {
				t.Fatalf("chunk at %d: %d %s %q", off, rec.Code, rec.Body.String(), rec.Header().Get("Upload-Offset"))
			}
			continue
		}
		// Final chunk → 200 Item.
		if rec.Code != 200 {
			t.Fatalf("final chunk: %d %s", rec.Code, rec.Body.String())
		}
		item := admin.json(rec)
		if item["path"] != "Videos/clip.bin" || item["size"].(float64) != float64(len(data)) || item["isDir"] != false {
			t.Errorf("final item = %v", item)
		}
		if !strings.HasPrefix(item["modified"].(string), "2024-05-06T") {
			t.Errorf("modified not applied: %v", item["modified"])
		}
	}
	got, err := os.ReadFile(filepath.Join(e.root, "Videos", "clip.bin"))
	if err != nil || sha(got) != sha(data) {
		t.Fatalf("assembled file differs (err=%v, len=%d)", err, len(got))
	}
	// Upload gone, part gone, folder hidden.
	admin.expect(admin.do("GET", "/api/uploads/"+id, ""), 404, "not_found")
	if _, err := os.Stat(filepath.Join(e.root, ".foldstow-uploads", id+".part")); !os.IsNotExist(err) {
		t.Error("part should be gone")
	}
	m = admin.expect(admin.do("GET", "/api/uploads", ""), 200, "")
	if len(m["uploads"].([]any)) != 0 {
		t.Error("list should be empty")
	}
	m = admin.expect(admin.do("GET", "/api/fs/demo", ""), 200, "")
	for _, it := range m["items"].([]any) {
		if it.(map[string]any)["name"] == ".foldstow-uploads" {
			t.Error(".foldstow-uploads listed")
		}
	}
	admin.expect(admin.do("GET", "/api/fs/demo/.foldstow-uploads", ""), 404, "not_found")
	admin.expect(admin.do("GET", "/api/raw/demo/.foldstow-uploads/x.part", ""), 404, "not_found")
	admin.expect(admin.do("POST", "/api/fs/demo/.foldstow-uploads", `{"type":"dir"}`), 404, "not_found")
	admin.expect(admin.do("PUT", "/api/fs/demo/.foldstow-uploads", "x"), 404, "not_found")
	m = admin.expect(admin.do("GET", "/api/search?source=demo&q=part&hidden=1", ""), 200, "")
	if len(m["items"].([]any)) != 0 {
		t.Error("part files searchable")
	}
	// Start another upload so the folder has content, then zip the root.
	_, id2 := createUpload(admin, `{"sourceId":"demo","path":"z.bin","size":10}`)
	rec = admin.do("GET", "/api/raw/demo", "")
	if bytes.Contains(rec.Body.Bytes(), []byte(".foldstow-uploads")) || bytes.Contains(rec.Body.Bytes(), []byte(id2+".part")) {
		t.Error("zip contains the uploads folder")
	}
	// Abort.
	admin.expect(admin.do("DELETE", "/api/uploads/"+id2, ""), 204, "")
	admin.expect(admin.do("DELETE", "/api/uploads/"+id2, ""), 404, "not_found")
	if _, err := os.Stat(filepath.Join(e.root, ".foldstow-uploads", id2+".part")); !os.IsNotExist(err) {
		t.Error("aborted part should be gone")
	}
}

func TestUploadOffsetsAndLimits(t *testing.T) {
	e := newAuthEnv(t)
	admin := setupAdmin(e)
	data := randomBytes(t, 3000)
	_, id := createUpload(admin, `{"sourceId":"demo","path":"a.bin","size":3000}`)

	// Wrong offset → 409 offset_mismatch with the current offset.
	rec := admin.patchChunk(id, 100, data[:100])
	m := admin.expect(rec, 409, "offset_mismatch")
	if m["offset"].(float64) != 0 || rec.Header().Get("Upload-Offset") != "0" {
		t.Errorf("mismatch body = %v hdr=%q", m, rec.Header().Get("Upload-Offset"))
	}
	admin.expect(admin.patchChunk(id, 0, data[:1000]), 204, "")
	m = admin.expect(admin.patchChunk(id, 0, data[:1000]), 409, "offset_mismatch")
	if m["offset"].(float64) != 1000 {
		t.Errorf("after first chunk mismatch offset = %v", m["offset"])
	}
	// Missing / bad headers.
	req := httptest.NewRequest("PATCH", "/api/uploads/"+id, bytes.NewReader(data[1000:1100]))
	admin.expect(admin.send(req, "Content-Type", offsetCT), 400, "bad_request")
	req = httptest.NewRequest("PATCH", "/api/uploads/"+id, bytes.NewReader(data[1000:1100]))
	admin.expect(admin.send(req, "Content-Type", "application/octet-stream", "Upload-Offset", "1000"), 415, "unsupported")
	// Chunk beyond the declared size.
	admin.expect(admin.patchChunk(id, 1000, append(data[1000:], 'x')), 400, "bad_request")
	if m := admin.expect(admin.do("GET", "/api/uploads/"+id, ""), 200, ""); m["offset"].(float64) != 1000 {
		t.Errorf("offset after rejected chunk = %v", m["offset"])
	}
	// Oversized chunk: Content-Length says so → 413 before reading.
	req = httptest.NewRequest("PATCH", "/api/uploads/"+id, bytes.NewReader(nil))
	req.ContentLength = UploadMaxChunk + 1
	admin.expect(admin.send(req, "Content-Type", offsetCT, "Upload-Offset", "1000"), 413, "too_large")
	// Oversized chunk with unknown length (chunked body) → 413 from MaxBytesReader.
	bigUpload, bigID := createUpload(admin, `{"sourceId":"demo","path":"big.bin","size":`+strconv.Itoa(UploadMaxChunk+2)+`}`)
	_ = bigUpload
	req = httptest.NewRequest("PATCH", "/api/uploads/"+bigID, io.LimitReader(zeroReader{}, UploadMaxChunk+1))
	req.ContentLength = -1
	admin.expect(admin.send(req, "Content-Type", offsetCT, "Upload-Offset", "0"), 413, "too_large")
	if m := admin.expect(admin.do("GET", "/api/uploads/"+bigID, ""), 200, ""); m["offset"].(float64) != 0 {
		t.Errorf("offset after oversized chunk = %v", m["offset"])
	}

	// Interrupted request: the reader fails after 500 bytes → offset unchanged,
	// next PATCH at the old offset overwrites the partial bytes.
	req = httptest.NewRequest("PATCH", "/api/uploads/"+id, &failingReader{data: data[1000:2000], failAfter: 500})
	req.ContentLength = 1000
	rec = admin.send(req, "Content-Type", offsetCT, "Upload-Offset", "1000")
	if rec.Code != 400 {
		t.Errorf("interrupted chunk: %d %s", rec.Code, rec.Body.String())
	}
	if m := admin.expect(admin.do("GET", "/api/uploads/"+id, ""), 200, ""); m["offset"].(float64) != 1000 {
		t.Errorf("offset after interruption = %v", m["offset"])
	}
	if fi, _ := os.Stat(filepath.Join(e.root, ".foldstow-uploads", id+".part")); fi.Size() != 1500 {
		t.Errorf("part size after interruption = %d (partial bytes expected on disk)", fi.Size())
	}
	// Resume: remaining bytes in two chunks; the part is truncated first.
	admin.expect(admin.patchChunk(id, 1000, data[1000:2000]), 204, "")
	rec = admin.patchChunk(id, 2000, data[2000:])
	if rec.Code != 200 {
		t.Fatalf("final: %d %s", rec.Code, rec.Body.String())
	}
	got, _ := os.ReadFile(filepath.Join(e.root, "a.bin"))
	if sha(got) != sha(data) {
		t.Error("file content differs after interruption + resume")
	}
	// Unknown ids.
	admin.expect(admin.do("GET", "/api/uploads/doesnotexist", ""), 404, "not_found")
	admin.expect(admin.do("GET", "/api/uploads/AAAAAAAAAAAAAAAAAAAAAA", ""), 404, "not_found")
	admin.expect(admin.patchChunk("AAAAAAAAAAAAAAAAAAAAAA", 0, data[:1]), 404, "not_found")
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 0
	}
	return len(p), nil
}

// failingReader yields data and then returns an error (a dropped client).
type failingReader struct {
	data      []byte
	failAfter int
	pos       int
}

func (f *failingReader) Read(p []byte) (int, error) {
	if f.pos >= f.failAfter {
		return 0, errors.New("connection reset by peer")
	}
	n := copy(p, f.data[f.pos:f.failAfter])
	f.pos += n
	return n, nil
}

func TestUploadCreateValidation(t *testing.T) {
	space := uint64(1 << 40)
	e := newAuthEnvOpts(t, envOpts{usage: func(*source.Source) source.Usage {
		return source.Usage{Total: 1 << 41, Used: 1<<41 - space, Free: space}
	}})
	admin := setupAdmin(e)
	anna := createAnna(e, admin)

	admin.expect(admin.do("POST", "/api/uploads", `{"sourceId":"nope","path":"x","size":1}`), 404, "unknown_source")
	admin.expect(admin.do("POST", "/api/uploads", `{"sourceId":"demo","path":"","size":1}`), 400, "invalid_name")
	admin.expect(admin.do("POST", "/api/uploads", `{"sourceId":"demo","path":"bad\\name","size":1}`), 400, "invalid_path")
	admin.expect(admin.do("POST", "/api/uploads", `{"sourceId":"demo","path":"../x","size":1}`), 400, "invalid_path")
	admin.expect(admin.do("POST", "/api/uploads", `{"sourceId":"demo","path":".foldstow-uploads/x","size":1}`), 404, "not_found")
	admin.expect(admin.do("POST", "/api/uploads", `{"sourceId":"demo","path":"x","size":0}`), 400, "bad_request")
	admin.expect(admin.do("POST", "/api/uploads", `{"sourceId":"demo","path":"x","size":1,"modified":"yesterday"}`), 400, "bad_request")
	admin.expect(admin.do("POST", "/api/uploads", `nope`), 400, "bad_request")
	admin.expect(admin.do("POST", "/api/uploads", `{"sourceId":"ro","path":"x","size":1}`), 403, "read_only")
	// Existing destination: conflict unless overwrite.
	admin.expect(admin.do("POST", "/api/uploads", `{"sourceId":"demo","path":"hello.txt","size":5}`), 409, "conflict")
	admin.expect(admin.do("POST", "/api/uploads", `{"sourceId":"demo","path":"Users","size":5,"overwrite":true}`), 409, "conflict")
	_, id := createUpload(admin, `{"sourceId":"demo","path":"hello.txt","size":5,"overwrite":true}`)
	rec := admin.patchChunk(id, 0, []byte("fresh"))
	if rec.Code != 200 {
		t.Fatalf("overwrite upload: %d %s", rec.Code, rec.Body.String())
	}
	if b, _ := os.ReadFile(filepath.Join(e.root, "hello.txt")); string(b) != "fresh" {
		t.Errorf("overwritten content = %q", b)
	}
	// Not enough space (fake usage: 1 TiB free).
	space = 100
	admin.expect(admin.do("POST", "/api/uploads", `{"sourceId":"demo","path":"huge.bin","size":101}`), 507, "insufficient_storage")
	admin.expect(admin.do("POST", "/api/uploads", `{"sourceId":"demo","path":"fits.bin","size":100}`), 201, "")
	space = 1 << 40

	// Destination appears before completion without overwrite → 409, upload kept at size; delete it.
	_, id = createUpload(admin, `{"sourceId":"demo","path":"late.txt","size":4}`)
	admin.expect(admin.do("PUT", "/api/fs/demo/late.txt", "first"), 201, "")
	rec = admin.patchChunk(id, 0, []byte("data"))
	admin.expect(rec, 409, "conflict")
	if rec.Header().Get("Upload-Offset") != "4" {
		t.Errorf("Upload-Offset after conflict = %q", rec.Header().Get("Upload-Offset"))
	}
	if m := admin.expect(admin.do("GET", "/api/uploads/"+id, ""), 200, ""); m["offset"].(float64) != 4 {
		t.Errorf("kept upload offset = %v", m["offset"])
	}
	// Resolve the conflict, then an empty PATCH at offset==size finalises.
	admin.expect(admin.do("DELETE", "/api/fs/demo/late.txt?permanent=1", ""), 204, "")
	rec = admin.patchChunk(id, 4, nil)
	if rec.Code != 200 {
		t.Fatalf("retry finalize: %d %s", rec.Code, rec.Body.String())
	}
	if b, _ := os.ReadFile(filepath.Join(e.root, "late.txt")); string(b) != "data" {
		t.Errorf("late.txt = %q", b)
	}

	// Scoped member: path relative to the grant, stored under Users/anna.
	m, aid := createUpload(anna, `{"sourceId":"demo","path":"clips/one.bin","size":3}`)
	if m["path"] != "clips/one.bin" {
		t.Errorf("anna path = %v", m["path"])
	}
	anna.expect(anna.do("POST", "/api/uploads", `{"sourceId":"demo","path":"../escape.bin","size":3}`), 400, "invalid_path")
	anna.expect(anna.do("POST", "/api/uploads", `{"sourceId":"ro","path":"x","size":3}`), 404, "unknown_source")
	// Other users cannot see it; admins can.
	bob := e.anon()
	admin.expect(admin.do("POST", "/api/admin/users", `{"username":"bob","password":"bobpass123","grants":[{"sourceId":"demo","level":"write","path":""}]}`), 201, "")
	bob.expect(bob.login("bob", "bobpass123"), 200, "")
	bob.expect(bob.do("GET", "/api/uploads/"+aid, ""), 404, "not_found")
	bob.expect(bob.patchChunk(aid, 0, []byte("x")), 404, "not_found")
	bob.expect(bob.do("DELETE", "/api/uploads/"+aid, ""), 404, "not_found")
	if l := bob.expect(bob.do("GET", "/api/uploads", ""), 200, "")["uploads"].([]any); len(l) != 0 {
		t.Errorf("bob sees others' uploads: %v", l)
	}
	m = admin.expect(admin.do("GET", "/api/uploads/"+aid, ""), 200, "")
	if m["path"] != "Users/anna/clips/one.bin" {
		t.Errorf("admin sees base path, got %v", m["path"])
	}
	if l := admin.expect(admin.do("GET", "/api/uploads?all=1", ""), 200, "")["uploads"].([]any); len(l) < 2 {
		t.Errorf("all=1 = %v", l)
	}
	bob.expect(bob.do("GET", "/api/uploads?all=1", ""), 403, "forbidden")
	rec = anna.patchChunk(aid, 0, []byte("abc"))
	if rec.Code != 200 || admin.json(rec)["path"] != "clips/one.bin" {
		t.Fatalf("anna final: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(e.root, "Users", "anna", "clips", "one.bin")); err != nil {
		t.Error("anna's file not under her grant")
	}

	// Read token: 403 read_only on create/patch/delete; grant downgraded to read: 403 on resume.
	tm := admin.expect(admin.do("POST", "/api/auth/tokens", `{"name":"r","scope":"read"}`), 201, "")
	rt := &client{env: e, bearer: tm["secret"].(string)}
	rt.expect(rt.do("POST", "/api/uploads", `{"sourceId":"demo","path":"t.bin","size":1}`), 403, "read_only")
	_, rid := createUpload(anna, `{"sourceId":"demo","path":"two.bin","size":2}`)
	rt.expect(rt.patchChunk(rid, 0, []byte("x")), 403, "read_only")
	rt.expect(rt.do("DELETE", "/api/uploads/"+rid, ""), 403, "read_only")
	rt.expect(rt.do("GET", "/api/uploads", ""), 200, "")
	admin.expect(admin.do("PATCH", "/api/admin/users/2", `{"grants":[{"sourceId":"demo","level":"read","path":"Users/anna"}]}`), 200, "")
	anna.expect(anna.patchChunk(rid, 0, []byte("xy")), 403, "read_only")
	// CSRF: cookie session without the header.
	anna.csrf = false
	anna.expect(anna.do("POST", "/api/uploads", `{"sourceId":"demo","path":"c.bin","size":1}`), 403, "csrf")
	anna.expect(anna.patchChunk(rid, 0, []byte("xy")), 403, "csrf")
	anna.expect(anna.do("DELETE", "/api/uploads/"+rid, ""), 403, "csrf")
	anna.expect(anna.do("GET", "/api/uploads", ""), 200, "")
	// Unauthenticated.
	e.anon().expect(e.anon().do("GET", "/api/uploads", ""), 401, "unauthorized")
}

func TestUploadBusy(t *testing.T) {
	e := newAuthEnv(t)
	admin := setupAdmin(e)
	_, id := createUpload(admin, `{"sourceId":"demo","path":"busy.bin","size":20}`)

	started := make(chan struct{})
	release := make(chan struct{})
	br := &blockingReader{data: []byte("0123456789"), started: started, release: release}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		req := httptest.NewRequest("PATCH", "/api/uploads/"+id, br)
		req.ContentLength = 10
		done <- admin.send(req, "Content-Type", offsetCT, "Upload-Offset", "0")
	}()
	<-started
	admin.expect(admin.patchChunk(id, 0, []byte("x")), 409, "busy")
	close(release)
	rec := <-done
	if rec.Code != 204 || rec.Header().Get("Upload-Offset") != "10" {
		t.Errorf("first PATCH after release: %d %s", rec.Code, rec.Body.String())
	}
	admin.expect(admin.patchChunk(id, 10, []byte("0123456789")), 200, "")
}

type blockingReader struct {
	data    []byte
	started chan struct{}
	release chan struct{}
	once    bool
	pos     int
}

func (b *blockingReader) Read(p []byte) (int, error) {
	if !b.once {
		b.once = true
		close(b.started)
		<-b.release
	}
	if b.pos >= len(b.data) {
		return 0, io.EOF
	}
	n := copy(p, b.data[b.pos:])
	b.pos += n
	return n, nil
}

func TestUploadCleanup(t *testing.T) {
	e := newAuthEnv(t)
	admin := setupAdmin(e)
	h := e.h.(*Handler)

	_, fresh := createUpload(admin, `{"sourceId":"demo","path":"fresh.bin","size":10}`)
	_, expired := createUpload(admin, `{"sourceId":"demo","path":"old.bin","size":10}`)
	_, noPart := createUpload(admin, `{"sourceId":"demo","path":"nopart.bin","size":10}`)
	os.Remove(filepath.Join(e.root, ".foldstow-uploads", noPart+".part"))
	orphan := filepath.Join(e.root, ".foldstow-uploads", "AAAAAAAAAAAAAAAAAAAAAA.part")
	os.WriteFile(orphan, []byte("x"), 0o600)
	old := time.Now().Add(-2 * time.Hour)
	os.Chtimes(orphan, old, old)
	recent := filepath.Join(e.root, ".foldstow-uploads", "BBBBBBBBBBBBBBBBBBBBBB.part")
	os.WriteFile(recent, []byte("x"), 0o600)

	// Hourly run at "now": the row without a part and the old orphan go, the
	// live uploads and the recent orphan (maybe mid-creation) stay.
	h.CleanupUploads(time.Now(), time.Hour)
	admin.expect(admin.do("GET", "/api/uploads/"+noPart, ""), 404, "not_found")
	admin.expect(admin.do("GET", "/api/uploads/"+fresh, ""), 200, "")
	admin.expect(admin.do("GET", "/api/uploads/"+expired, ""), 200, "")
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Error("old orphan part should be removed")
	}
	if _, err := os.Stat(recent); err != nil {
		t.Error("recent orphan part should survive the hourly run")
	}
	// 25 h later every upload created above has expired: rows and parts go.
	h.CleanupUploads(time.Now().Add(25*time.Hour), time.Hour)
	admin.expect(admin.do("GET", "/api/uploads/"+expired, ""), 404, "not_found")
	admin.expect(admin.do("GET", "/api/uploads/"+fresh, ""), 404, "not_found")
	if _, err := os.Stat(filepath.Join(e.root, ".foldstow-uploads", expired+".part")); !os.IsNotExist(err) {
		t.Error("expired part should be removed")
	}
	// Start-up run (minOrphanAge 0) removes it.
	h.CleanupUploads(time.Now(), 0)
	if _, err := os.Stat(recent); !os.IsNotExist(err) {
		t.Error("start-up run should remove every orphan")
	}
	// A live upload survives a run at the current time.
	_, live := createUpload(admin, `{"sourceId":"demo","path":"live.bin","size":10}`)
	h.CleanupUploads(time.Now(), time.Hour)
	admin.expect(admin.do("GET", "/api/uploads/"+live, ""), 200, "")
	if _, err := os.Stat(filepath.Join(e.root, ".foldstow-uploads", live+".part")); err != nil {
		t.Error("live part removed")
	}
	h.CleanupUploads(time.Now().Add(2*time.Hour), time.Hour)
	admin.expect(admin.do("GET", "/api/uploads/"+live, ""), 200, "")
}
