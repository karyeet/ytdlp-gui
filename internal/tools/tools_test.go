package tools

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/karyeet/ytdlp-gui/internal/localfs"
)

func testSum(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

func fixtureSignature(t *testing.T, k *rsa.PrivateKey, text string, stamp uint32) signedList {
	t.Helper()
	prefix, _ := hex.DecodeString("0400010a001d162104ac0cbbe6848d6a873464af4e57cf65933b5a75810502")
	fields := binary.BigEndian.AppendUint32(prefix, stamp)
	hash := sha512.Sum512(append(append([]byte(text), fields...), 4, 255, 0, 0, 0, 35))
	sig, err := rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA512, hash[:])
	if err != nil {
		t.Fatal(err)
	}
	extra, _ := hex.DecodeString("000a091057cf65933b5a7581")
	body := append(append(fields, extra...), hash[:2]...)
	for sig[0] == 0 {
		sig = sig[1:]
	}
	bits := len(sig) * 8
	for x := sig[0]; x < 128; x <<= 1 {
		bits--
	}
	body = append(binary.BigEndian.AppendUint16(body, uint16(bits)), sig...)
	return signedList{[]byte(text), append(binary.BigEndian.AppendUint16([]byte{137}, uint16(len(body))), body...)}
}

func TestSignedDownloads(t *testing.T) {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	asset := assetName()
	data := []byte("new verified downloader")
	sums := testSum(data) + "  " + asset + "\n"
	stamp := starterTime + 60
	signed := fixtureSignature(t, k, sums, stamp)
	if h, s := signed.verify(&k.PublicKey, asset); h != testSum(data) || s != stamp {
		t.Fatal("valid signature rejected", h, s)
	}
	for _, m := range []signedList{
		{}, {[]byte("changed"), signed.Signature}, fixtureSignature(t, k, sums+sums, stamp),
		fixtureSignature(t, k, "xyz  "+asset, stamp), fixtureSignature(t, k, strings.Replace(sums, asset, asset+"-other", 1), stamp),
	} {
		if h, _ := m.verify(&k.PublicKey, asset); h != "" {
			t.Fatal("accepted malformed manifest")
		}
	}
	for _, i := range []int{0, 2, 3, 16, 35, 41, 50, 52, 54, len(signed.Signature) - 1} {
		m := signed
		m.Signature = bytes.Clone(signed.Signature)
		m.Signature[i] ^= 1
		if h, _ := m.verify(&k.PublicKey, asset); h != "" {
			t.Fatalf("signature byte %d ignored", i)
		}
	}
	if h, _ := signed.verify(releaseKey(), asset); h != "" {
		t.Fatal("wrong signer")
	}
	cache := t.TempDir()
	const starter = "trusted-starter"
	responses := map[string][]byte{"SHA2-256SUMS": signed.Sums, "SHA2-256SUMS.sig": signed.Signature, asset: data}
	calls := 0
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if !strings.HasPrefix(r.URL.String(), "https://github.com/yt-dlp/yt-dlp/releases/latest/download/") {
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(responses[filepath.Base(r.URL.Path)]))}, nil
	})}
	choose := func(dir string) string {
		u := updater{key: &k.PublicKey, client: client}
		return u.selectTool(t.Context(), dir, starter)
	}
	for _, bad := range [][]byte{nil, []byte("corrupt")} {
		responses[asset] = bad
		if choose(cache) != starter {
			t.Fatal("corrupt update executed")
		}
	}
	responses[asset] = data
	responses["SHA2-256SUMS.sig"] = fixtureSignature(t, k, sums, starterTime).Signature
	if choose(cache) != starter {
		t.Fatal("replay accepted")
	}
	responses["SHA2-256SUMS.sig"] = signed.Signature
	u := updater{key: &k.PublicKey, client: client}
	path := u.selectTool(t.Context(), cache, starter)
	if !matches(path, testSum(data)) {
		t.Fatal("verified update missing", path)
	}
	snapshot := calls
	if u.selectTool(t.Context(), cache, starter) != path || calls != snapshot {
		t.Fatal("unnecessary network access")
	}
	responses["SHA2-256SUMS.sig"] = fixtureSignature(t, k, sums, stamp-1).Signature
	if choose(cache) != path || calls != snapshot+2 {
		t.Fatal("cache rollback")
	}
	responses["SHA2-256SUMS.sig"] = nil
	if choose(cache) != path {
		t.Fatal("offline cache not used")
	}
	if err := os.WriteFile(path, []byte("tampered"), 0700); err != nil {
		t.Fatal(err)
	}
	if u.selectTool(t.Context(), cache, starter) != starter {
		t.Fatal("tampered cache used")
	}
	responses["SHA2-256SUMS.sig"] = signed.Signature
	if choose(path) != starter {
		t.Fatal("cache path is a file")
	}
	if !matches(choose(cache), testSum(data)) {
		t.Fatal("valid update did not repair tampering")
	}
	updated := []byte("even newer")
	next := fixtureSignature(t, k, testSum(updated)+"  "+asset+"\n", stamp+1)
	responses[asset], responses["SHA2-256SUMS"], responses["SHA2-256SUMS.sig"] = updated, next.Sums, next.Signature
	blocked := filepath.Join(cache, testSum(updated)+DownloaderSuffix)
	if err := os.Mkdir(blocked, 0700); err != nil {
		t.Fatal(err)
	}
	if choose(cache) != path {
		t.Fatal("failed update lost previous executable")
	}
	os.Remove(blocked)
	if choose(cache) != blocked {
		t.Fatal("newer release rejected")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("old executable retained")
	}
	if choose("") != starter {
		t.Fatal("missing cache root")
	}
}

func TestFetchLimits(t *testing.T) {
	for _, url := range []string{"http://github.com/a", "https://github.com.evil.test/a", "https://user@github.com/a", "https://github.com:123/"} {
		r, _ := http.NewRequest("GET", url, nil)
		if allowToolRedirect(r, nil) == nil {
			t.Fatal(url)
		}
	}
	r, _ := http.NewRequest("GET", "https://release-assets.githubusercontent.com/a", nil)
	if allowToolRedirect(r, nil) != nil || allowToolRedirect(r, make([]*http.Request, 6)) == nil {
		t.Fatal("bad redirect policy")
	}
	for _, status := range []int{0, 200, 500} {
		client := &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
			if status == 0 {
				return nil, io.ErrUnexpectedEOF
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("too big"))}, nil
		})}
		if fetchTool(context.Background(), client, "a", 3) != nil {
			t.Fatal("accepted failed or oversized response")
		}
	}
}

func TestBundle(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PATH", root)
	if _, err := Prepare(t.Context(), t.TempDir(), t.TempDir(), ""); err == nil {
		t.Fatal("unpackaged application trusted PATH")
	}
	tools := filepath.Join(root, "tools")
	if err := os.Mkdir(tools, 0700); err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	var digests []string
	names := []string{"yt-dlp", "deno", "ffmpeg", "ffprobe"}
	for _, name := range names {
		digests = append(digests, testSum([]byte(name)))
		if err := os.WriteFile(filepath.Join(tools, BundledName(name)), []byte(name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	hashes := strings.Join(digests, ",")
	got, err := VerifyBundle(tools, folder, hashes)
	if err != nil || got.Deno != filepath.Join(tools, "deno"+ExecutableSuffix) || got.FFmpeg == "" || got.YTDLP == "" {
		t.Fatal(got, err)
	}
	for _, unsafe := range []string{tools, filepath.Join(tools, "sub")} {
		if _, err := VerifyBundle(tools, unsafe, hashes); err == nil {
			t.Fatal("unsafe destination")
		}
	}
	for _, name := range names {
		path := filepath.Join(tools, BundledName(name))
		os.WriteFile(path, []byte("changed"), 0700)
		if _, err := VerifyBundle(tools, folder, hashes); err == nil {
			t.Fatal(name)
		}
		os.WriteFile(path, []byte(name), 0700)
	}
	if matches(tools, "") || matches(filepath.Join(root, "absent"), "") {
		t.Fatal("non-file")
	}
	link := filepath.Join(root, "link")
	if os.Symlink(got.Deno, link) == nil && matches(link, digests[1]) {
		t.Fatal("followed symlink")
	}
}

func TestBundledRun(t *testing.T) {
	dir := t.TempDir()
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("LocalAppData", root)
	t.Setenv("XDG_CACHE_HOME", root)
	oldUpdates := updates
	t.Cleanup(func() { updates = oldUpdates })

	updates.checked = true
	var sums []string
	for _, name := range []string{"yt-dlp", "deno", "ffmpeg", "ffprobe"} {
		if err := os.WriteFile(filepath.Join(dir, BundledName(name)), []byte(name), 0700); err != nil {
			t.Fatal(err)
		}
		sums = append(sums, testSum([]byte(name)))
	}
	packagedHashes := strings.Join(sums, ",")
	bundledTools := func(ctx context.Context, folder string) (Paths, error) {
		return Prepare(ctx, folder, dir, packagedHashes)
	}
	base, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bundledTools(t.Context(), filepath.Join(base, "ytdlp-gui", "updates")); err == nil {
		t.Fatal("cache destination accepted")
	}
	if _, err := bundledTools(t.Context(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "ffprobe"+ExecutableSuffix)
	info, _ := os.Stat(path)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if matchesRegular(path, info, sums[3]) {
		t.Fatal("removed file")
	}
	if localfs.ReplaceFile(filepath.Join(path, "missing", "tool"), []byte("data"), 0700) {
		t.Fatal("missing staging directory")
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (fn transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }
