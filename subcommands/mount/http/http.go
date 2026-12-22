package http

/*
 * Copyright (c) 2025 Gilles Chehade <gilles@poolp.org>
 *
 * Permission to use, copy, modify, and distribute this software for any
 * purpose with or without fee is hereby granted, provided that the above
 * copyright notice and this permission notice appear in all copies.
 *
 * THE SOFTWARE IS PROVIDED "AS IS" AND THE AUTHOR DISCLAIMS ALL WARRANTIES
 * WITH REGARD TO THIS SOFTWARE INCLUDING ALL IMPLIED WARRANTIES OF
 * MERCHANTABILITY AND FITNESS. IN NO EVENT SHALL THE AUTHOR BE LIABLE FOR
 * ANY SPECIAL, DIRECT, INDIRECT, OR CONSEQUENTIAL DAMAGES OR ANY DAMAGES
 * WHATSOEVER RESULTING FROM LOSS OF USE, DATA OR PROFITS, WHETHER IN AN
 * ACTION OF CONTRACT, NEGLIGENCE OR OTHER TORTIOUS ACTION, ARISING OUT OF
 * OR IN CONNECTION WITH THE USE OR PERFORMANCE OF THIS SOFTWARE.
 */

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/PlakarKorp/kloset/locate"
	"github.com/PlakarKorp/kloset/objects"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/kloset/snapshot"
	"github.com/PlakarKorp/kloset/snapshot/header"
	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/PlakarKorp/plakar/cached"
	"github.com/PlakarKorp/plakar/server/httpd"
)

type ListFn func(ctx context.Context, w http.ResponseWriter, r *http.Request)
type OpenFn func(ctx context.Context, snapshot string) (fs.FS, error)

const rebuildInterval = 10 * time.Second

// Each open file holds read-ahead buffers, bound memory by limiting clients count
const maxClientCount = 16
const clientWriteTimeout = 60 * time.Second

// Holds the candidate list of snapshots, and refreshes from store with
// debouncing.
type snapList struct {
	ctx           *appcontext.AppContext
	repo          *repository.Repository
	locateOptions *locate.LocateOptions

	mtx         sync.Mutex
	ids         []objects.MAC
	lastRebuild time.Time
}

func (s *snapList) Get() ([]objects.MAC, error) {
	s.mtx.Lock()
	defer s.mtx.Unlock()

	if err := s.rebuild(); err != nil {
		return nil, err
	}

	return s.ids, nil
}

// This is the hotpath (called on every file), so we only debounce here.
func (s *snapList) Has(mac objects.MAC) (bool, error) {
	s.mtx.Lock()
	defer s.mtx.Unlock()

	if time.Since(s.lastRebuild) > rebuildInterval {
		if err := s.rebuild(); err != nil {
			return false, err
		}
	}

	return slices.Contains(s.ids, mac), nil
}

func (s *snapList) rebuild() error {
	_, err := cached.RebuildStateFromStore(s.ctx, s.repo.Configuration().RepositoryID, s.ctx.StoreConfig, false)
	if err != nil {
		return err
	}

	ids, _, err := locate.Match(s.repo, s.locateOptions)
	if err != nil {
		return err
	}

	s.ids = ids
	s.lastRebuild = time.Now()
	return nil
}

// ExecuteHTTP serves the snapshots over HTTP at mountpoint. The files it
// serves are decrypted, so unless token is empty every request must carry
// it as an Authorization Bearer header.
func ExecuteHTTP(ctx *appcontext.AppContext, repo *repository.Repository, mountpoint string, locateOptions *locate.LocateOptions, chrootfs fs.FS, token string) (int, error) {
	addr := strings.TrimPrefix(mountpoint, "http://")

	var handler http.Handler

	lister := &snapList{ctx: ctx, repo: repo, locateOptions: locateOptions}

	handler = NewDynamicSnapshotHandler(
		func(innertctx context.Context, w http.ResponseWriter, r *http.Request) {
			snapshotIDs, err := lister.Get()
			if err != nil {
				http.Error(w, "failed to build candidate snapshot list", http.StatusInternalServerError)
				return
			}

			headers := make([]header.Header, 0, len(snapshotIDs))
			for _, snapID := range snapshotIDs {
				snap, err := snapshot.Load(repo, snapID)
				if err != nil {
					continue
				}
				headers = append(headers, *snap.Header)
				snap.Close()
			}

			sort.Slice(headers, func(i, j int) bool {
				return bytes.Compare(headers[i].Identifier[:], headers[j].Identifier[:]) < 0
			})

			fmt.Fprintf(w, "<!doctype html>\n")
			fmt.Fprintf(w, "<meta name=\"viewport\" content=\"width=device-width\">\n")
			fmt.Fprintf(w, "<pre>\n")
			for _, hdr := range headers {
				snapURL := fmt.Sprintf("/%x/", hdr.Identifier)
				fmt.Fprintf(w, "<a href=\"%s\">%x</a>\n", snapURL, hdr.Identifier[0:4])
			}
			fmt.Fprintf(w, "</pre>\n")
		},
		func(innerctx context.Context, snapshotID_string string) (fs.FS, error) {
			snapshotID, err := hex.DecodeString(snapshotID_string)
			if err != nil {
				return nil, err
			}
			if len(snapshotID) != len(objects.MAC{}) {
				return nil, fmt.Errorf("invalid snapshot id %q", snapshotID_string)
			}

			has, err := lister.Has(objects.MAC(snapshotID))
			if err != nil {
				return nil, fmt.Errorf("failed to build candidate list: %w", err)
			}

			if !has {
				return nil, fs.ErrNotExist
			}

			snap, err := snapshot.Load(repo, objects.MAC(snapshotID))
			if err != nil {
				return nil, err
			}
			defer snap.Close()

			return snap.Filesystem()
		},
	)

	if chrootfs != nil {
		handler = http.FileServer(http.FS(chrootfs))
	}
	handler = sameOriginOnly(handler)
	handler = limitTransfersHandler(handler, chrootfs != nil, maxClientCount)

	srv := &http.Server{
		Addr:    addr,
		Handler: httpd.Auth(token, handler),
		// Optional: bind request contexts to app ctx
		BaseContext: func(_ net.Listener) context.Context { return ctx },
	}

	errCh := make(chan error, 1)
	go func() {
		ctx.GetLogger().Info("HTTP serving at http://%s", addr)
		if token == "" {
			ctx.GetLogger().Warn("HTTP mount serves decrypted files without authentication")
		}
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	// Wait for either ctx cancellation (Ctrl-C in your app) or server error.
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
		<-errCh // wait for ListenAndServe to return
		return 0, nil
	case err := <-errCh:
		if err != nil {
			return 1, err
		}
		return 0, nil
	}
}

// For no-auth serves, we need this to drop replies from another origin
// (script/image etc).
func sameOriginOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

type stallWriter struct {
	http.ResponseWriter
	rc      *http.ResponseController
	timeout time.Duration
}

func (sw *stallWriter) Write(b []byte) (int, error) {
	if err := sw.rc.SetWriteDeadline(time.Now().Add(sw.timeout)); err != nil {
		return 0, err
	}
	return sw.ResponseWriter.Write(b)
}

func (sw *stallWriter) Unwrap() http.ResponseWriter {
	return sw.ResponseWriter
}

func limitTransfersHandler(next http.Handler, chroot bool, limit int) http.Handler {
	slots := make(chan struct{}, limit)
	return http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		serve := func() {
			next.ServeHTTP(&stallWriter{
				ResponseWriter: writer,
				rc:             http.NewResponseController(writer),
				timeout:        clientWriteTimeout,
			}, req)
		}

		// keep listing query out of the limited client slots
		if !chroot && cleanPath(req.URL.Path) == "/" {
			serve()
			return
		}

		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			writer.Header().Set("Retry-After", "10")
			http.Error(writer, "too many concurrent transfers", http.StatusServiceUnavailable)
			return
		}
		serve()
	})
}

func cleanPath(urlPath string) string {
	p := path.Clean(urlPath)
	if p == "." {
		p = "/"
	}
	return p
}

func NewDynamicSnapshotHandler(list ListFn, open OpenFn) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := cleanPath(r.URL.Path)

		if p == "/" {
			list(r.Context(), w, r)
			return
		}

		p = strings.TrimPrefix(p, "/")
		snap, _, _ := strings.Cut(p, "/")

		snapFS, err := open(r.Context(), snap)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) || errors.Is(err, snapshot.ErrNotFound) {
				http.NotFound(w, r)
				return
			}
			http.Error(w, "failed to open snapshot", http.StatusInternalServerError)
			return
		}
		http.StripPrefix("/"+snap, http.FileServer(http.FS(snapFS))).ServeHTTP(w, r)
	})
}
