package config

import (
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// ChangeCallback is called when the config file changes.
// It receives the new config and an error (non-nil if the new file is invalid).
type ChangeCallback func(newCfg *Config, err error)

// Watcher watches a config file for changes and calls registered callbacks.
// It coalesces rapid changes (e.g. editor save → tmp → rename) using a
// debounce window.
type Watcher struct {
	path      string
	debounce  time.Duration
	callbacks []ChangeCallback

	watcher *fsnotify.Watcher
	done    chan struct{}
	once    sync.Once
}

// WatcherOption configures a Watcher.
type WatcherOption func(*Watcher)

// WithDebounce sets the debounce window for file change events.
// Default is 500ms.
func WithDebounce(d time.Duration) WatcherOption {
	return func(w *Watcher) { w.debounce = d }
}

// NewWatcher creates a config file watcher.
// It watches the parent directory of the config file to catch renames
// (which is how most editors atomically save files).
func NewWatcher(path string, cb ChangeCallback, opts ...WatcherOption) (*Watcher, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}

	// Verify the file exists before starting the watcher.
	if _, statErr := os.Stat(absPath); statErr != nil {
		return nil, statErr
	}

	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}

	w := &Watcher{
		path:      absPath,
		debounce:  500 * time.Millisecond,
		callbacks: []ChangeCallback{cb},
		watcher:   fsw,
		done:      make(chan struct{}),
	}

	for _, opt := range opts {
		opt(w)
	}

	// Watch the directory (not just the file) so we catch renames/creates.
	dir := filepath.Dir(absPath)
	if err := fsw.Add(dir); err != nil {
		fsw.Close()
		return nil, err
	}

	go w.loop()

	slog.Info("config watcher started", "path", absPath, "debounce", w.debounce)
	return w, nil
}

func (w *Watcher) loop() {
	var (
		timer  *time.Timer
		timerC <-chan time.Time
	)

	for {
		select {
		case event, ok := <-w.watcher.Events:
			if !ok {
				return
			}

			// Only care about our specific file
			if filepath.Clean(event.Name) != w.path {
				continue
			}

			// Trigger on write, create, or rename (atomic save)
			if event.Op&(fsnotify.Write|fsnotify.Create) == 0 {
				continue
			}

			// Debounce: reset the timer on every qualifying event
			if timer == nil {
				timer = time.NewTimer(w.debounce)
				timerC = timer.C
			} else {
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(w.debounce)
			}

		case <-timerC:
			timer = nil
			timerC = nil
			w.reload()

		case err, ok := <-w.watcher.Errors:
			if !ok {
				return
			}
			slog.Error("config watcher error", "error", err)

		case <-w.done:
			return
		}
	}
}

func (w *Watcher) reload() {
	slog.Info("config file changed, reloading", "path", w.path)

	cfg, err := Load(w.path)
	for _, cb := range w.callbacks {
		cb(cfg, err)
	}
}

// Close stops the file watcher.
func (w *Watcher) Close() error {
	w.once.Do(func() {
		close(w.done)
	})
	return w.watcher.Close()
}
