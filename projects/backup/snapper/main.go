// snapper takes a read-only btrfs snapshot of a share before Zerobyte
// backs it up, and deletes it after. Zerobyte calls it through its
// pre-backup and post-backup webhooks.
package main

import (
	"crypto/subtle"
	"log"
	"net/http"
	"os"
	"sync"

	"snapper/btrfs"
)

// The only shares snapper touches. The URL picks one by name.
var shares = map[string]string{
	"docker":  "/sources/docker",
	"homes":   "/sources/homes",
	"archive": "/sources/archive",
	"library": "/sources/library",
	"forge":   "/sources/forge",
	"media":   "/sources/media",
}

// Each share gets <root>/<share>/snap. Zerobyte backs up <root>/<share>.
const (
	root = "/snapshots"
	name = "snap"
)

func main() {
	secret := os.Getenv("HOOK_SECRET")
	if len(secret) < 32 {
		log.Fatal("HOOK_SECRET must be at least 32 characters")
	}

	var locks sync.Map // share -> *sync.Mutex

	handle := func(create bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			share := r.PathValue("share")
			src, known := shares[share]
			given := r.Header.Get("X-Zerobyte-Hook-Secret")
			if !known || subtle.ConstantTimeCompare([]byte(given), []byte(secret)) != 1 {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}

			lock, _ := locks.LoadOrStore(share, &sync.Mutex{})
			lock.(*sync.Mutex).Lock()
			defer lock.(*sync.Mutex).Unlock()

			dir := root + "/" + share
			// Delete first: a missed post-hook can leave a snapshot behind.
			err := btrfs.Delete(dir, name)
			if err == nil && create {
				err = btrfs.Snapshot(src, dir, name)
			}
			if err != nil {
				log.Printf("%s: %v", r.URL.Path, err)
				http.Error(w, "failed", http.StatusInternalServerError)
				return
			}
			log.Printf("%s: ok", r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		}
	}

	http.HandleFunc("POST /pre/{share}", handle(true))
	http.HandleFunc("POST /post/{share}", handle(false))
	log.Fatal(http.ListenAndServe(":9000", nil))
}
