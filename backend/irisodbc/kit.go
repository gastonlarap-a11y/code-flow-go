// Package irisodbc fetches InterSystems' own ODBC kit for macOS and opens IRIS connections through
// it (15-dbml.md DBML-030).
//
// The kit is two libraries out of InterSystems' published archive: its driver
// (`libirisodbcur6435.so`) and the unixODBC driver manager it ships beside it (`libodbc.2.dylib`).
// Both are loaded at run time by `github.com/slingdata-io/godbc`, which needs no cgo, so a Mac
// without them still starts CoraFlow: only an IRIS connection needs them, and the first one fetches
// them (21-requirements.md, the second named exception to "the app never installs anything").
package irisodbc

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/gastonlarap-a11y/coraflow/backend/platform"
)

// The kit this build fetches. Changing the version is changing all three together.
const (
	kitVersion = "2026.2.0.221.0"

	// kitURL is pinned to the commit that added the archive, not to `main`: the repository has
	// already deleted older kits once (2026-10-14), and a commit keeps what it held.
	kitURL = "https://raw.githubusercontent.com/intersystems-community/iris-driver-distribution/" +
		"345b7cfaad097466d3e72251a222a8467e40ae5a/ODBC/mac/ODBC-" + kitVersion + "-macos.tar.gz"

	// kitDigest is the archive's SHA-256, recorded when it was read on 2026-12-15. The bytes are
	// checked against this, never against anything the server says.
	kitDigest = "3e10a03c94e53d5ef7be6e94b0359c1052f57fe91e7f8c080539d1a0c26dae4f"

	// maxKitBytes caps the download. The archive is about 2 MB.
	maxKitBytes = 32 << 20
)

// The two files taken out of the archive, by their exact path in it. Nothing else is extracted, so
// no entry name can place a file outside the kit's folder.
const (
	managerEntry = "bin/libodbc.2.dylib"
	driverEntry  = "bin/libirisodbcur6435.so"
)

var (
	// ErrUnsupportedPlatform: the kit is fetched for macOS on Apple silicon only.
	ErrUnsupportedPlatform = errors.New("InterSystems IRIS connections need macOS on Apple silicon: " +
		"the ODBC kit CoraFlow fetches is built for it only")
	// ErrUnverified: the archive did not hash to the recorded digest. Nothing is kept.
	ErrUnverified = errors.New("the InterSystems ODBC kit could not be verified")
)

// Libraries are the kit's two files on disk.
type Libraries struct {
	// Manager is unixODBC's driver manager, the library godbc loads.
	Manager string
	// Driver is InterSystems' driver, named in each connection string.
	Driver string
}

// Kit fetches the libraries once and opens connections through them.
type Kit struct {
	dir    string
	client *http.Client

	// What the tests replace; production uses the constants above.
	url, digest string
	supported   bool

	mu sync.Mutex
	// loaded is the manager godbc has loaded, "" until the first connection. godbc loads it once per
	// process, so every later connection goes through the same one.
	loaded string
	// broken is set when loading panicked: godbc then holds a half-registered library, and nothing
	// more can go through it until CoraFlow restarts.
	broken error
}

// New builds the kit under `{base}/drivers/iris-odbc`.
func New(paths platform.Paths, client *http.Client) *Kit {
	return &Kit{
		dir:       filepath.Join(paths.Drivers(), "iris-odbc"),
		client:    client,
		url:       kitURL,
		digest:    kitDigest,
		supported: runtime.GOOS == "darwin" && runtime.GOARCH == "arm64",
	}
}

// Ensure returns the kit's libraries, fetching them first if they are not on disk.
func (k *Kit) Ensure(ctx context.Context) (Libraries, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.ensureLocked(ctx)
}

func (k *Kit) ensureLocked(ctx context.Context) (Libraries, error) {
	if !k.supported {
		return Libraries{}, ErrUnsupportedPlatform
	}

	final := filepath.Join(k.dir, kitVersion)
	libraries := Libraries{
		Manager: filepath.Join(final, filepath.Base(managerEntry)),
		Driver:  filepath.Join(final, filepath.Base(driverEntry)),
	}
	if present(libraries) {
		return libraries, nil
	}

	if err := os.MkdirAll(k.dir, platform.DirPerm); err != nil {
		return Libraries{}, fmt.Errorf("create the ODBC kit folder: %w", err)
	}
	if err := k.fetch(ctx, final); err != nil {
		return Libraries{}, err
	}
	if !present(libraries) {
		return Libraries{}, fmt.Errorf("%w: the archive did not hold %s and %s", ErrUnverified, managerEntry, driverEntry)
	}
	return libraries, nil
}

func present(libraries Libraries) bool {
	for _, path := range []string{libraries.Manager, libraries.Driver} {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return false
		}
	}
	return true
}

// fetch downloads the archive, checks its digest, and extracts the two libraries into `final`.
//
// The archive goes to a temporary file and the libraries to a temporary folder renamed into place
// at the end, so an interrupted fetch leaves nothing that `present` would accept.
func (k *Kit) fetch(ctx context.Context, final string) error {
	archive, err := os.CreateTemp(k.dir, ".download-*.tar.gz")
	if err != nil {
		return fmt.Errorf("create a temporary file for the ODBC kit: %w", err)
	}
	defer func() {
		_ = archive.Close()
		_ = os.Remove(archive.Name())
	}()

	if err := k.download(ctx, archive); err != nil {
		return err
	}

	staging, err := os.MkdirTemp(k.dir, ".staging-*")
	if err != nil {
		return fmt.Errorf("create a temporary folder for the ODBC kit: %w", err)
	}
	defer func() { _ = os.RemoveAll(staging) }()

	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("read the ODBC kit back: %w", err)
	}
	if err := extract(archive, staging); err != nil {
		return err
	}

	// A folder left by an earlier, interrupted run would make the rename fail.
	if err := os.RemoveAll(final); err != nil {
		return fmt.Errorf("clear the ODBC kit folder: %w", err)
	}
	if err := os.Rename(staging, final); err != nil {
		return fmt.Errorf("put the ODBC kit in place: %w", err)
	}
	return nil
}

// download writes the archive into `into`, hashing it on the way, and refuses it unless it matches
// the recorded digest.
func (k *Kit) download(ctx context.Context, into *os.File) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, k.url, nil)
	if err != nil {
		return fmt.Errorf("build the ODBC kit request: %w", err)
	}
	response, err := k.client.Do(request)
	if err != nil {
		return fmt.Errorf("download the InterSystems ODBC kit: %w", err)
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("download the InterSystems ODBC kit: the server answered %s", response.Status)
	}

	hash := sha256.New()
	written, err := io.Copy(io.MultiWriter(into, hash), io.LimitReader(response.Body, maxKitBytes+1))
	if err != nil {
		return fmt.Errorf("download the InterSystems ODBC kit: %w", err)
	}
	if written > maxKitBytes {
		return fmt.Errorf("%w: it is larger than %d bytes", ErrUnverified, maxKitBytes)
	}

	got := hex.EncodeToString(hash.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(got), []byte(k.digest)) != 1 {
		return fmt.Errorf("%w: its SHA-256 is %s, expected %s", ErrUnverified, got, k.digest)
	}
	return nil
}

// extract copies the two known entries out of a gzipped tar into `dir`, and nothing else.
func extract(archive io.Reader, dir string) error {
	compressed, err := gzip.NewReader(archive)
	if err != nil {
		return fmt.Errorf("%w: it is not a gzip archive: %w", ErrUnverified, err)
	}
	defer func() { _ = compressed.Close() }()

	wanted := map[string]bool{managerEntry: true, driverEntry: true}
	entries := tar.NewReader(compressed)
	for {
		header, err := entries.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%w: it is not a tar archive: %w", ErrUnverified, err)
		}
		if !wanted[header.Name] || header.Typeflag != tar.TypeReg {
			continue
		}
		if err := writeLibrary(filepath.Join(dir, filepath.Base(header.Name)), entries, header.Size); err != nil {
			return err
		}
	}
}

func writeLibrary(path string, from io.Reader, size int64) error {
	if size <= 0 || size > maxKitBytes {
		return fmt.Errorf("%w: %s has an implausible size", ErrUnverified, filepath.Base(path))
	}
	// Executable by the owner, as the archive ships it: dlopen needs to map it.
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o750) //nolint:gosec // a library this process loads
	if err != nil {
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	if _, err := io.CopyN(file, from, size); err != nil {
		_ = file.Close()
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	return nil
}
