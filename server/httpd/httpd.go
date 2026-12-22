package httpd

import (
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/PlakarKorp/integration-sdk"
	"github.com/PlakarKorp/kloset/connectors/storage"
	"github.com/PlakarKorp/kloset/objects"
)

var ErrInvalidResourceType = fmt.Errorf("invalid resource type")
var ErrInvalidMAC = fmt.Errorf("invalid MAC")
var ErrInvalidRange = fmt.Errorf("invalid range")
var ErrInvalidStorageFlag = fmt.Errorf("invalid storage flag")

type server struct {
	store    storage.Store
	noDelete bool
}

// Do not remove: It's needed by the http.ResponseController to reach the real
// writer. Needed by the SetWriteDeadline in getResponse.
func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (s *server) openRepository(w http.ResponseWriter, r *http.Request) {
	serializedConfig, err := s.store.Open(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Write(serializedConfig)
}

func (s *server) listResource(w http.ResponseWriter, r *http.Request) {
	typ, flag, err := getResource(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	var indexes []*integration.StorageResourceEntry
	for sre, err := range s.store.List(r.Context(), typ, flag) {
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		indexes = append(indexes, sre)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(indexes)
}

func (s *server) getResource(w http.ResponseWriter, r *http.Request) {
	typ, flag, err := getResource(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	mac, err := getMac(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	rg, err := getRange(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	rd, err := s.store.Get(r.Context(), typ, flag, mac, rg)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rd.Close()

	w.Header().Set("Content-Type", "application/octet-stream")
	if n, err := io.Copy(w, rd); err != nil {
		if n == 0 {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		// Prevent go from ending the stream with the "good end", and just cut
		// the response so that the other side can notice. (There is no
		// Content-Length to detect).
		if err := http.NewResponseController(w).SetWriteDeadline(time.Unix(1, 0)); err != nil {
			log.Printf("%q: failed to abort the reply: %v", r.URL.Path, err)
		}
	}
}

func (s *server) putResource(w http.ResponseWriter, r *http.Request) {
	typ, flag, err := getResource(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	mac, err := getMac(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Without -allow-delete the store is append-only: overwriting an
	// existing packfile or state destroys data just like deleting it.
	// Locks are exempt, a running backup refreshes its lock in place.
	if s.noDelete && typ != storage.StorageResourceLock {
		if rd, err := s.store.Get(r.Context(), typ, flag, mac, nil); err == nil {
			rd.Close()
			http.Error(w, "not allowed to overwrite", http.StatusConflict)
			return
		}
	}

	if _, err = s.store.Put(r.Context(), typ, flag, mac, r.Body); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (s *server) deleteResource(w http.ResponseWriter, r *http.Request) {
	typ, flag, err := getResource(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if s.noDelete && typ != storage.StorageResourceLock {
		http.Error(w, "not allowed to delete", http.StatusForbidden)
		return
	}

	mac, err := getMac(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if err := s.store.Delete(r.Context(), typ, flag, mac); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func Auth(token string, next http.Handler) http.Handler {
	if token == "" {
		return next
	}

	expect := fmt.Sprint("Bearer ", token)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if subtle.ConstantTimeCompare([]byte(auth), []byte(expect)) == 0 {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func Logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sr := &statusRecorder{ResponseWriter: w, status: 200}

		start := time.Now()
		next.ServeHTTP(sr, r)
		log.Printf("%d %s %s %v", sr.status, r.Method, r.URL.Path, time.Since(start))
	})
}

func Mux(store storage.Store, noDelete bool) http.Handler {
	s := server{
		store:    store,
		noDelete: noDelete,
	}

	mux := http.NewServeMux()

	mux.HandleFunc("GET /", s.openRepository)

	mux.HandleFunc("GET /resources/{resource}", s.listResource)
	mux.HandleFunc("GET /resources/{resource}/{mac}", s.getResource)
	mux.HandleFunc("PUT /resources/{resource}/{mac}", s.putResource)
	mux.HandleFunc("DELETE /resources/{resource}/{mac}", s.deleteResource)

	return mux
}

func getResource(r *http.Request) (storage.StorageResource, integration.StorageFlag, error) {
	sFlag := r.URL.Query().Get("flag")
	var flag integration.StorageFlag
	if sFlag != "" {
		iFlag, err := strconv.ParseUint(sFlag, 10, 32)
		if err != nil {
			return 0, 0, ErrInvalidStorageFlag
		}
		flag = integration.StorageFlag(iFlag)
	}

	switch r.PathValue("resource") {
	case "packfiles":
		return storage.StorageResourcePackfile, flag, nil
	case "states":
		return storage.StorageResourceState, flag, nil
	case "locks":
		return storage.StorageResourceLock, flag, nil
	case "eccpackfiles":
		return storage.StorageResourceECCPackfile, flag, nil
	case "eccstates":
		return storage.StorageResourceECCState, flag, nil
	default:
		return 0, 0, ErrInvalidResourceType
	}
}

func getMac(r *http.Request) (objects.MAC, error) {
	mac, err := hex.DecodeString(r.PathValue("mac"))
	if err != nil {
		return objects.NilMac, ErrInvalidMAC
	}

	if len(mac) != 32 {
		return objects.NilMac, ErrInvalidMAC
	}

	return objects.MAC(mac), nil
}

// Only support fmt.Sprintf("bytes=<offset>-<offset+length>")
func getRange(r *http.Request) (*storage.Range, error) {
	var rng storage.Range
	var err error

	s := r.Header.Get("Range")
	if s == "" {
		return nil, nil
	}

	s, found := strings.CutPrefix(s, "bytes=")
	if !found {
		return nil, ErrInvalidRange
	}

	start, stop, found := strings.Cut(s, "-")
	if !found {
		return nil, ErrInvalidRange
	}

	rng.Offset, err = strconv.ParseUint(start, 10, 64)
	if err != nil {
		return nil, ErrInvalidRange
	}

	end, err := strconv.ParseUint(stop, 10, 64)
	if err != nil {
		return nil, ErrInvalidRange
	}

	if end <= rng.Offset {
		return nil, ErrInvalidRange
	}

	len := end - rng.Offset
	if len > math.MaxUint32 {
		return nil, ErrInvalidRange
	}

	rng.Length = uint32(len)

	return &rng, nil
}
