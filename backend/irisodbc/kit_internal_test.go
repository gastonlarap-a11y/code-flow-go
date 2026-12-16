package irisodbc

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/coraflow/backend/platform"
)

type entry struct {
	name     string
	body     string
	typeflag byte
}

func archiveOf(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buffer bytes.Buffer
	compressed := gzip.NewWriter(&buffer)
	archive := tar.NewWriter(compressed)
	for _, e := range entries {
		typeflag := e.typeflag
		if typeflag == 0 {
			typeflag = tar.TypeReg
		}
		header := &tar.Header{Name: e.name, Mode: 0o755, Size: int64(len(e.body)), Typeflag: typeflag}
		if typeflag != tar.TypeReg {
			header.Size = 0
			header.Linkname = e.body
		}
		require.NoError(t, archive.WriteHeader(header))
		if typeflag == tar.TypeReg {
			_, err := archive.Write([]byte(e.body))
			require.NoError(t, err)
		}
	}
	require.NoError(t, archive.Close())
	require.NoError(t, compressed.Close())
	return buffer.Bytes()
}

func digestOf(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// kitServing builds a kit whose download answers `body`, counting the requests.
func kitServing(t *testing.T, body []byte, digest string) (*Kit, *atomic.Int32) {
	t.Helper()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		_, _ = w.Write(body)
	}))
	t.Cleanup(server.Close)

	kit := New(platform.NewPaths(t.TempDir()), server.Client())
	kit.url, kit.digest, kit.supported = server.URL, digest, true
	return kit, &requests
}

var goodEntries = []entry{
	{name: "ODBCinstall", body: "#!/bin/sh"},
	{name: managerEntry, body: "manager bytes"},
	{name: driverEntry, body: "driver bytes"},
	{name: "bin/libiodbc.dylib", body: "not wanted"},
}

func TestEnsure(t *testing.T) {
	t.Run("fetches the two libraries and nothing else", func(t *testing.T) {
		body := archiveOf(t, goodEntries...)
		kit, requests := kitServing(t, body, digestOf(body))

		libraries, err := kit.Ensure(t.Context())
		require.NoError(t, err)

		manager, err := os.ReadFile(libraries.Manager)
		require.NoError(t, err)
		assert.Equal(t, "manager bytes", string(manager))
		driver, err := os.ReadFile(libraries.Driver)
		require.NoError(t, err)
		assert.Equal(t, "driver bytes", string(driver))

		files, err := os.ReadDir(filepath.Dir(libraries.Driver))
		require.NoError(t, err)
		assert.Len(t, files, 2, "only the two named entries are extracted")
		assert.Equal(t, int32(1), requests.Load())
	})

	t.Run("does not download again when the kit is on disk", func(t *testing.T) {
		body := archiveOf(t, goodEntries...)
		kit, requests := kitServing(t, body, digestOf(body))

		_, err := kit.Ensure(t.Context())
		require.NoError(t, err)
		_, err = kit.Ensure(t.Context())
		require.NoError(t, err)
		assert.Equal(t, int32(1), requests.Load())
	})

	t.Run("refuses a wrong digest and keeps nothing", func(t *testing.T) {
		body := archiveOf(t, goodEntries...)
		kit, _ := kitServing(t, body, digestOf([]byte("something else")))

		_, err := kit.Ensure(t.Context())
		require.ErrorIs(t, err, ErrUnverified)

		files, err := os.ReadDir(kit.dir)
		require.NoError(t, err)
		assert.Empty(t, files, "neither the archive nor a staging folder is left behind")
	})

	t.Run("ignores an entry that would land outside the kit's folder", func(t *testing.T) {
		body := archiveOf(t,
			entry{name: "../../escaped", body: "x"},
			entry{name: "/bin/libodbc.2.dylib", body: "absolute"},
			entry{name: managerEntry, body: "manager bytes"},
			entry{name: driverEntry, body: "driver bytes"},
		)
		kit, _ := kitServing(t, body, digestOf(body))

		libraries, err := kit.Ensure(t.Context())
		require.NoError(t, err)
		manager, err := os.ReadFile(libraries.Manager)
		require.NoError(t, err)
		assert.Equal(t, "manager bytes", string(manager))
		assert.NoFileExists(t, filepath.Join(filepath.Dir(kit.dir), "escaped"))
	})

	t.Run("a link in place of a library is not followed", func(t *testing.T) {
		body := archiveOf(t,
			entry{name: managerEntry, body: "/etc/passwd", typeflag: tar.TypeSymlink},
			entry{name: driverEntry, body: "driver bytes"},
		)
		kit, _ := kitServing(t, body, digestOf(body))

		_, err := kit.Ensure(t.Context())
		require.ErrorIs(t, err, ErrUnverified)
	})

	t.Run("two callers at once download once", func(t *testing.T) {
		body := archiveOf(t, goodEntries...)
		kit, requests := kitServing(t, body, digestOf(body))

		var wg sync.WaitGroup
		errs := make([]error, 4)
		for i := range errs {
			wg.Go(func() { _, errs[i] = kit.Ensure(t.Context()) })
		}
		wg.Wait()
		for _, err := range errs {
			require.NoError(t, err)
		}
		assert.Equal(t, int32(1), requests.Load())
	})

	t.Run("a server error is reported and nothing is kept", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "gone", http.StatusNotFound)
		}))
		t.Cleanup(server.Close)
		kit := New(platform.NewPaths(t.TempDir()), server.Client())
		kit.url, kit.supported = server.URL, true

		_, err := kit.Ensure(t.Context())
		require.ErrorContains(t, err, "404")
	})

	t.Run("an unsupported platform is refused before any download", func(t *testing.T) {
		body := archiveOf(t, goodEntries...)
		kit, requests := kitServing(t, body, digestOf(body))
		kit.supported = false

		_, err := kit.Ensure(t.Context())
		require.ErrorIs(t, err, ErrUnsupportedPlatform)
		assert.Equal(t, int32(0), requests.Load())
	})
}

func TestOpenRefusesOnceBroken(t *testing.T) {
	kit := New(platform.NewPaths(t.TempDir()), http.DefaultClient)
	kit.broken = ErrUnverified

	_, err := kit.Open(t.Context(), func(string) string { return "" })
	require.ErrorIs(t, err, ErrUnverified)
}
