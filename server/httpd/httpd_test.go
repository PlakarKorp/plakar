package httpd

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"

	"github.com/PlakarKorp/integration-sdk"
	"github.com/PlakarKorp/integration-sdk/location"
	"github.com/PlakarKorp/kloset/connectors/storage"
	"github.com/PlakarKorp/kloset/objects"
	"github.com/stretchr/testify/require"
)

// fakeStore is a minimal storage.Store that records the calls the httpd
// handlers make and returns canned responses. We only implement the methods
// the handlers actually call — Open, List, Put, Get, Delete — and panic on
// the rest so an accidentally widened handler surface is loud.
type fakeStore struct {
	openConfig []byte
	openErr    error

	listResources map[storage.StorageResource][]objects.MAC
	listErr       error

	getData   map[storage.StorageResource]map[objects.MAC][]byte
	getErr    error
	getReader io.ReadCloser // if set, returned by Get instead of getData

	deleteErr error
	putErr    error

	// recorded
	lastGetType storage.StorageResource
	lastGetFlag storage.StorageFlag
	lastGetMAC  objects.MAC
	lastGetRng  *storage.Range
	lastPutData []byte
	lastPutType storage.StorageResource
	lastPutMAC  objects.MAC
	lastDelType storage.StorageResource
	lastDelMAC  objects.MAC
}

func (f *fakeStore) Open(ctx context.Context) ([]byte, error) {
	return f.openConfig, f.openErr
}

func (f *fakeStore) List(ctx context.Context, typ storage.StorageResource, flag storage.StorageFlag) iter.Seq2[*integration.StorageResourceEntry, error] {
	return func(yield func(*integration.StorageResourceEntry, error) bool) {
		if f.listErr != nil {
			yield(nil, f.listErr)
			return
		}
		for _, mac := range f.listResources[typ] {
			if !yield(&integration.StorageResourceEntry{MAC: mac}, nil) {
				return
			}
		}
	}
}

func (f *fakeStore) Get(ctx context.Context, typ storage.StorageResource, flag storage.StorageFlag, mac objects.MAC, rg *storage.Range) (io.ReadCloser, error) {
	f.lastGetType, f.lastGetFlag, f.lastGetMAC, f.lastGetRng = typ, flag, mac, rg
	if f.getErr != nil {
		return nil, f.getErr
	}
	if f.getReader != nil {
		return f.getReader, nil
	}
	data, ok := f.getData[typ][mac]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func (f *fakeStore) Put(ctx context.Context, typ storage.StorageResource, flag storage.StorageFlag, mac objects.MAC, rd io.Reader) (int64, error) {
	f.lastPutType, f.lastPutMAC = typ, mac
	data, _ := io.ReadAll(rd)
	f.lastPutData = data
	return int64(len(data)), f.putErr
}

func (f *fakeStore) Delete(ctx context.Context, typ storage.StorageResource, flag storage.StorageFlag, mac objects.MAC) error {
	f.lastDelType, f.lastDelMAC = typ, mac
	return f.deleteErr
}

// Unused methods — panic so an accidentally widened surface is loud.
func (f *fakeStore) Create(context.Context, []byte) error { panic("unused") }
func (f *fakeStore) Ping(context.Context) error           { panic("unused") }
func (f *fakeStore) Origin() string                       { panic("unused") }
func (f *fakeStore) Type() string                         { panic("unused") }
func (f *fakeStore) Root() string                         { panic("unused") }
func (f *fakeStore) Flags() location.Flags                { panic("unused") }
func (f *fakeStore) Mode(context.Context) (storage.Mode, error) {
	panic("unused")
}
func (f *fakeStore) Size(context.Context) (int64, error) { panic("unused") }
func (f *fakeStore) Close(context.Context) error         { panic("unused") }

// makeMAC returns a 32-byte MAC whose first byte is the given value.
// 32 bytes is what objects.MAC and the httpd path validator require.
func makeMAC(first byte) objects.MAC {
	var m objects.MAC
	m[0] = first
	return m
}

// ---------- pure parser helpers ----------

func TestGetResource_KnownTypes(t *testing.T) {
	cases := map[string]storage.StorageResource{
		"packfiles":    storage.StorageResourcePackfile,
		"states":       storage.StorageResourceState,
		"locks":        storage.StorageResourceLock,
		"eccpackfiles": storage.StorageResourceECCPackfile,
		"eccstates":    storage.StorageResourceECCState,
	}
	for name, want := range cases {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/resources/"+name, nil)
			req.SetPathValue("resource", name)
			got, flag, err := getResource(req)
			require.NoError(t, err)
			require.Equal(t, want, got)
			require.Equal(t, storage.StorageFlag(0), flag)
		})
	}
}

func TestGetResource_Flag(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/resources/packfiles?flag=1", nil)
	req.SetPathValue("resource", "packfiles")
	typ, flag, err := getResource(req)
	require.NoError(t, err)
	require.Equal(t, storage.StorageResourcePackfile, typ)
	require.Equal(t, storage.StorageHot, flag)
}

func TestGetResource_InvalidFlag(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/resources/packfiles?flag=hot", nil)
	req.SetPathValue("resource", "packfiles")
	_, _, err := getResource(req)
	require.ErrorIs(t, err, ErrInvalidStorageFlag)
}

func TestGetResource_Invalid(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/resources/bogus", nil)
	req.SetPathValue("resource", "bogus")
	if _, _, err := getResource(req); !errors.Is(err, ErrInvalidResourceType) {
		t.Fatalf("err = %v, want ErrInvalidResourceType", err)
	}
}

func TestGetMac_ValidHex(t *testing.T) {
	mac := makeMAC(0xde)
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.SetPathValue("mac", hex.EncodeToString(mac[:]))
	got, err := getMac(req)
	require.NoError(t, err)
	require.Equal(t, mac, got)
}

func TestGetMac_NonHex(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.SetPathValue("mac", "notvalidhex")
	if _, err := getMac(req); !errors.Is(err, ErrInvalidMAC) {
		t.Fatalf("err = %v, want ErrInvalidMAC", err)
	}
}

func TestGetMac_WrongLength(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.SetPathValue("mac", "deadbeef") // valid hex, 4 bytes — too short
	if _, err := getMac(req); !errors.Is(err, ErrInvalidMAC) {
		t.Fatalf("err = %v, want ErrInvalidMAC", err)
	}
}

func TestGetRange_Empty(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	rng, err := getRange(req)
	require.NoError(t, err)
	require.Nil(t, rng, "range should be nil when Range header is absent")
}

func TestGetRange_Valid(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Range", "bytes=10-30")
	rng, err := getRange(req)
	require.NoError(t, err)
	require.NotNil(t, rng)
	require.Equal(t, uint64(10), rng.Offset)
	require.Equal(t, uint32(20), rng.Length)
}

func TestGetRange_InvalidPrefix(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Range", "items=10-30")
	if _, err := getRange(req); !errors.Is(err, ErrInvalidRange) {
		t.Fatalf("err = %v, want ErrInvalidRange", err)
	}
}

func TestGetRange_NoDash(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Range", "bytes=10")
	if _, err := getRange(req); !errors.Is(err, ErrInvalidRange) {
		t.Fatalf("err = %v, want ErrInvalidRange", err)
	}
}

func TestGetRange_NonNumericStart(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Range", "bytes=x-30")
	if _, err := getRange(req); !errors.Is(err, ErrInvalidRange) {
		t.Fatalf("err = %v", err)
	}
}

func TestGetRange_NonNumericEnd(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Range", "bytes=10-y")
	if _, err := getRange(req); !errors.Is(err, ErrInvalidRange) {
		t.Fatalf("err = %v", err)
	}
}

func TestGetRange_EndBeforeStart(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Range", "bytes=100-50")
	if _, err := getRange(req); !errors.Is(err, ErrInvalidRange) {
		t.Fatalf("err = %v", err)
	}
}

func TestGetRange_EndEqualStart(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Range", "bytes=50-50")
	if _, err := getRange(req); !errors.Is(err, ErrInvalidRange) {
		t.Fatalf("err = %v", err)
	}
}

func TestGetRange_LengthOverflowsUint32(t *testing.T) {
	// A range whose length exceeds math.MaxUint32 is rejected.
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Range", "bytes=0-4294967296") // length = 2^32 > MaxUint32
	if _, err := getRange(req); !errors.Is(err, ErrInvalidRange) {
		t.Fatalf("err = %v, want ErrInvalidRange", err)
	}
}

// ---------- handlers ----------

func TestOpenRepository_Ok(t *testing.T) {
	store := &fakeStore{openConfig: []byte("wrapped-config-bytes")}
	mux := Mux(store, false)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "application/octet-stream", rec.Header().Get("Content-Type"))
	require.Equal(t, "wrapped-config-bytes", rec.Body.String())
}

func TestOpenRepository_StoreError(t *testing.T) {
	store := &fakeStore{openErr: errors.New("disk on fire")}
	mux := Mux(store, false)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.Contains(t, rec.Body.String(), "disk on fire")
}

func TestListResource_Ok(t *testing.T) {
	mac := makeMAC(0xab)
	store := &fakeStore{
		listResources: map[storage.StorageResource][]objects.MAC{
			storage.StorageResourcePackfile: {mac},
		},
	}
	mux := Mux(store, false)

	req := httptest.NewRequest(http.MethodGet, "/resources/packfiles", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	var got []integration.StorageResourceEntry
	err := json.NewDecoder(rec.Body).Decode(&got)
	require.NoError(t, err)
	require.Equal(t, 1, len(got), "got %v, want [%v]", got, mac)
	require.Equal(t, mac, got[0].MAC)
}

func TestListResource_BadType(t *testing.T) {
	store := &fakeStore{}
	mux := Mux(store, false)

	req := httptest.NewRequest(http.MethodGet, "/resources/bogus", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	require.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestListResource_StoreError(t *testing.T) {
	store := &fakeStore{listErr: errors.New("list failed")}
	mux := Mux(store, false)

	req := httptest.NewRequest(http.MethodGet, "/resources/packfiles", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
}

func TestGetResourceHandler_Ok(t *testing.T) {
	mac := makeMAC(0x42)
	store := &fakeStore{
		getData: map[storage.StorageResource]map[objects.MAC][]byte{
			storage.StorageResourcePackfile: {mac: []byte("payload")},
		},
	}
	mux := Mux(store, false)

	req := httptest.NewRequest(http.MethodGet, "/resources/packfiles/"+hex.EncodeToString(mac[:]), nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "payload", rec.Body.String())
	require.Equal(t, storage.StorageResourcePackfile, store.lastGetType)
	require.Equal(t, mac, store.lastGetMAC)
}

func TestGetResourceHandler_WithRange(t *testing.T) {
	mac := makeMAC(0x42)
	store := &fakeStore{
		getData: map[storage.StorageResource]map[objects.MAC][]byte{
			storage.StorageResourcePackfile: {mac: []byte("payload")},
		},
	}
	mux := Mux(store, false)

	req := httptest.NewRequest(http.MethodGet, "/resources/packfiles/"+hex.EncodeToString(mac[:]), nil)
	req.Header.Set("Range", "bytes=2-5")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.NotNil(t, store.lastGetRng)
	require.Equal(t, uint64(2), store.lastGetRng.Offset)
	require.Equal(t, uint32(3), store.lastGetRng.Length)
}

func TestGetResourceHandler_BadType(t *testing.T) {
	mac := makeMAC(0x42)
	store := &fakeStore{}
	mux := Mux(store, false)

	req := httptest.NewRequest(http.MethodGet, "/resources/bogus/"+hex.EncodeToString(mac[:]), nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	require.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestGetResourceHandler_BadMAC(t *testing.T) {
	store := &fakeStore{}
	mux := Mux(store, false)

	req := httptest.NewRequest(http.MethodGet, "/resources/packfiles/short", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	require.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestGetResourceHandler_BadRange(t *testing.T) {
	mac := makeMAC(0x42)
	store := &fakeStore{}
	mux := Mux(store, false)

	req := httptest.NewRequest(http.MethodGet, "/resources/packfiles/"+hex.EncodeToString(mac[:]), nil)
	req.Header.Set("Range", "items=garbage")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	require.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestGetResourceHandler_StoreError(t *testing.T) {
	mac := makeMAC(0x42)
	store := &fakeStore{getErr: errors.New("missing")}
	mux := Mux(store, false)

	req := httptest.NewRequest(http.MethodGet, "/resources/packfiles/"+hex.EncodeToString(mac[:]), nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
}

// errReadCloser fails on its first Read, when getResource has not replied yet.
type errReadCloser struct{}

func (errReadCloser) Read([]byte) (int, error) { return 0, errors.New("read failed") }
func (errReadCloser) Close() error             { return nil }

func TestGetResourceHandler_ReadError(t *testing.T) {
	mac := makeMAC(0x42)
	store := &fakeStore{getReader: errReadCloser{}}
	mux := Mux(store, false)

	req := httptest.NewRequest(http.MethodGet, "/resources/packfiles/"+hex.EncodeToString(mac[:]), nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
}

// countingZeros is an object without end that counts the bytes read from it.
type countingZeros struct{ n atomic.Int64 }

func (c *countingZeros) Read(p []byte) (int, error) {
	clear(p)
	c.n.Add(int64(len(p)))
	return len(p), nil
}

// When the client leaves its reply unread, the server must not take more from
// the store than fits in the socket buffers.
func TestGetResourceHandler_Streams(t *testing.T) {
	mac := makeMAC(0x42)
	object := &countingZeros{}
	store := &fakeStore{getReader: io.NopCloser(io.LimitReader(object, 256<<20))}
	srv := httptest.NewServer(Logging(Mux(store, false)))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/resources/packfiles/" + hex.EncodeToString(mac[:]))
	require.NoError(t, err)
	defer resp.Body.Close()

	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Less(t, object.n.Load(), int64(64<<20))
}

// A store that fails after the status has gone out cannot be reported with one:
// the transfer has to break, so that the client never holds a truncated object
// it believes to be complete.
func TestGetResourceHandler_ReadErrorMidway(t *testing.T) {
	for _, http2 := range []bool{false, true} {
		for _, sent := range []int{100, 1 << 20} {
			t.Run(fmt.Sprintf("http2=%v/sent=%d", http2, sent), func(t *testing.T) {
				mac := makeMAC(0x42)
				store := &fakeStore{getReader: io.NopCloser(io.MultiReader(
					strings.NewReader(strings.Repeat("x", sent)),
					iotest.ErrReader(errors.New("read failed"))))}
				srv := httptest.NewUnstartedServer(Logging(Mux(store, false)))
				srv.EnableHTTP2 = http2
				srv.StartTLS()
				defer srv.Close()

				resp, err := srv.Client().Get(srv.URL + "/resources/packfiles/" + hex.EncodeToString(mac[:]))
				if err != nil {
					return // the reply broke before its headers arrived
				}
				defer resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					_, err = io.ReadAll(resp.Body)
					require.Error(t, err)
				}
			})
		}
	}
}

func TestPutResource_Ok(t *testing.T) {
	mac := makeMAC(0x42)
	store := &fakeStore{}
	mux := Mux(store, false)

	req := httptest.NewRequest(http.MethodPut,
		"/resources/packfiles/"+hex.EncodeToString(mac[:]), strings.NewReader("body-bytes"))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, []byte("body-bytes"), store.lastPutData)
}

func TestPutResource_BadType(t *testing.T) {
	mac := makeMAC(0x42)
	mux := Mux(&fakeStore{}, false)

	req := httptest.NewRequest(http.MethodPut,
		"/resources/bogus/"+hex.EncodeToString(mac[:]), strings.NewReader("x"))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	require.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestPutResource_BadMAC(t *testing.T) {
	mux := Mux(&fakeStore{}, false)

	req := httptest.NewRequest(http.MethodPut,
		"/resources/packfiles/short", strings.NewReader("x"))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	require.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestPutResource_StoreError(t *testing.T) {
	mac := makeMAC(0x42)
	mux := Mux(&fakeStore{putErr: errors.New("write failed")}, false)

	req := httptest.NewRequest(http.MethodPut,
		"/resources/packfiles/"+hex.EncodeToString(mac[:]), strings.NewReader("x"))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
}

func TestPutResource_NoDelete_ExistingRefused(t *testing.T) {
	mac := makeMAC(0x42)
	for name, typ := range map[string]storage.StorageResource{
		"packfiles": storage.StorageResourcePackfile,
		"states":    storage.StorageResourceState,
	} {
		t.Run(name, func(t *testing.T) {
			store := &fakeStore{
				getData: map[storage.StorageResource]map[objects.MAC][]byte{
					typ: {mac: []byte("original")},
				},
			}
			mux := Mux(store, true) // noDelete=true

			req := httptest.NewRequest(http.MethodPut,
				"/resources/"+name+"/"+hex.EncodeToString(mac[:]), strings.NewReader("PWNED"))
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)

			require.Equal(t, http.StatusConflict, rec.Code)
			require.Nil(t, store.lastPutData)
		})
	}
}

func TestPutResource_NoDelete_NewOk(t *testing.T) {
	mac := makeMAC(0x42)
	store := &fakeStore{}
	mux := Mux(store, true) // noDelete=true

	req := httptest.NewRequest(http.MethodPut,
		"/resources/packfiles/"+hex.EncodeToString(mac[:]), strings.NewReader("body-bytes"))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, []byte("body-bytes"), store.lastPutData)
}

func TestPutResource_NoDelete_LockOverwriteOk(t *testing.T) {
	mac := makeMAC(0x42)
	store := &fakeStore{
		getData: map[storage.StorageResource]map[objects.MAC][]byte{
			storage.StorageResourceLock: {mac: []byte("old-lock")},
		},
	}
	mux := Mux(store, true) // noDelete=true

	req := httptest.NewRequest(http.MethodPut,
		"/resources/locks/"+hex.EncodeToString(mac[:]), strings.NewReader("new-lock"))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, []byte("new-lock"), store.lastPutData)
}

func TestPutResource_AllowDelete_OverwriteOk(t *testing.T) {
	mac := makeMAC(0x42)
	store := &fakeStore{
		getData: map[storage.StorageResource]map[objects.MAC][]byte{
			storage.StorageResourcePackfile: {mac: []byte("original")},
		},
	}
	mux := Mux(store, false) // noDelete=false

	req := httptest.NewRequest(http.MethodPut,
		"/resources/packfiles/"+hex.EncodeToString(mac[:]), strings.NewReader("replacement"))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, []byte("replacement"), store.lastPutData)
}

func TestDeleteResource_Ok(t *testing.T) {
	mac := makeMAC(0x42)
	store := &fakeStore{}
	mux := Mux(store, false)
	req := httptest.NewRequest(http.MethodDelete,
		"/resources/packfiles/"+hex.EncodeToString(mac[:]), nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, storage.StorageResourcePackfile, store.lastDelType)
	require.Equal(t, mac, store.lastDelMAC)
}

func TestDeleteResource_NoDelete_LockAllowed(t *testing.T) {
	mac := makeMAC(0x42)
	store := &fakeStore{}
	mux := Mux(store, true) // noDelete=true

	req := httptest.NewRequest(http.MethodDelete,
		"/resources/locks/"+hex.EncodeToString(mac[:]), nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, storage.StorageResourceLock, store.lastDelType)
	require.Equal(t, mac, store.lastDelMAC)
}

func TestDeleteResource_Forbidden(t *testing.T) {
	mac := makeMAC(0x42)
	mux := Mux(&fakeStore{}, true) // noDelete=true

	req := httptest.NewRequest(http.MethodDelete,
		"/resources/packfiles/"+hex.EncodeToString(mac[:]), nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	require.Equal(t, http.StatusForbidden, rec.Code)
}

func TestDeleteResource_BadType(t *testing.T) {
	mac := makeMAC(0x42)
	mux := Mux(&fakeStore{}, false)

	req := httptest.NewRequest(http.MethodDelete,
		"/resources/bogus/"+hex.EncodeToString(mac[:]), nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	require.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestDeleteResource_BadMAC(t *testing.T) {
	mux := Mux(&fakeStore{}, false)

	req := httptest.NewRequest(http.MethodDelete, "/resources/packfiles/short", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	require.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestDeleteResource_StoreError(t *testing.T) {
	mac := makeMAC(0x42)
	mux := Mux(&fakeStore{deleteErr: errors.New("nope")}, false)

	req := httptest.NewRequest(http.MethodDelete,
		"/resources/packfiles/"+hex.EncodeToString(mac[:]), nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
}

func TestAuth(t *testing.T) {
	token := "nestor"
	mux := Auth(token, Mux(&fakeStore{}, false))

	var req *http.Request
	var rec *httptest.ResponseRecorder

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	require.Equal(t, http.StatusUnauthorized, rec.Code,
		"expected 401 without token")

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer flan")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	require.Equal(t, http.StatusUnauthorized, rec.Code,
		"expected 401 with a bad token")

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code,
		"expected 200 with the right token")
}
