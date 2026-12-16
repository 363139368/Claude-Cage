package diagnostics

import (
	"archive/zip"
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// Export accepts only an explicit metadata map and fixed-name supplements. It
// never traverses the profile or includes configuration, projects or credentials.
func (s *Store) Export(w io.Writer, version string, guest []byte, guestState string) error {
	return s.export(w, version, guest, guestState, false)
}

// ExportOfflineClient reads only current client logs. A local workload's
// saved network checks and old log files belong to the full application.
func (s *Store) ExportOfflineClient(w io.Writer, version string) error {
	return s.export(w, version, nil, "controller unavailable; client logs only", true)
}

func (s *Store) export(w io.Writer, version string, guest []byte, guestState string, clientOnly bool) error {
	return s.withLock(func() error {
		remove := os.Remove
		if clientOnly {
			remove = func(string) error { return nil }
		}
		files, err := s.retainedLocked(0, remove)
		if err != nil {
			return err
		}
		archive := zip.NewWriter(w)
		add := func(name string, b []byte) error {
			f, err := archive.Create(name)
			if err != nil {
				return err
			}
			_, err = f.Write(b)
			return err
		}
		var safety []byte
		safetyState := "not applicable"
		if !clientOnly {
			safety, safetyState = s.safetySnapshot()
		}
		meta, _ := json.MarshalIndent(map[string]any{"format": 1, "created_at": s.now().UTC().Format(time.RFC3339), "app_version": version, "os": runtime.GOOS, "arch": runtime.GOARCH, "go_version": runtime.Version(), "retention_days": RetentionDays, "host_max_bytes": MaxBytes, "guest_max_bytes": 10 << 20, "guest_collection": Redact(guestState), "safety_collection": safetyState}, "", "  ")
		if err := add("manifest.json", meta); err != nil {
			return err
		}
		if err := add("README.txt", []byte("Cage diagnostic bundle. Logs are redacted automatically. Review before sharing. No project files, terminal sessions, configuration or browser history are collected. Guest collection is best effort; see manifest.json.\n")); err != nil {
			return err
		}
		if len(safety) > 0 {
			if err := add("safety/latest-report.json", safety); err != nil {
				return err
			}
		}
		for _, file := range files {
			path := filepath.Join(s.dir, file.Name())
			f, err := privateFile(path, os.O_RDONLY)
			if err != nil {
				return err
			}
			target, err := archive.Create("logs/" + file.Name())
			if err != nil {
				f.Close()
				return err
			}
			scan := bufio.NewScanner(io.LimitReader(f, s.fileBytes+MaxMessage*8))
			scan.Buffer(make([]byte, 4096), MaxMessage*8)
			for scan.Scan() {
				var event Event
				if json.Unmarshal(scan.Bytes(), &event) != nil {
					continue
				}
				event.Message = Redact(event.Message)
				event.Source = Redact(event.Source)
				b, _ := json.Marshal(event)
				if _, err = target.Write(append(b, '\n')); err != nil {
					f.Close()
					return err
				}
			}
			scanErr := scan.Err()
			f.Close()
			if scanErr != nil {
				return scanErr
			}
		}
		if len(guest) > 0 {
			if err := add("guest/services.log", []byte(Redact(string(guest)))); err != nil {
				return err
			}
		}
		return archive.Close()
	})
}
