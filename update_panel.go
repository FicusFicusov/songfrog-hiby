package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type updater struct {
	app, data string
}

func deviceUpdater() *updater {
	exe, e := os.Executable()
	data, e2 := filepath.EvalSymlinks(os.Getenv("COMPAS_APP_DATA"))
	if e != nil || e2 != nil || filepath.Base(exe) != "songfrog" {
		return nil
	}
	app := filepath.Dir(exe)
	root := filepath.Dir(filepath.Dir(app))
	if app != filepath.Join(root, ".apps/songfrog") || data != filepath.Join(root, ".apps-data/songfrog") {
		return nil
	}
	return &updater{app, data}
}
func (u *updater) pending() string { return filepath.Join(u.data, ".update-v1") }
func (u *updater) recover() error  { return recoverUpdate(u.app, u.pending(), installedFiles()) }
func wifiReady() bool {
	state, e := os.ReadFile("/sys/class/net/wlan0/operstate")
	return e == nil && (strings.TrimSpace(string(state)) == "up" || strings.TrimSpace(string(state)) == "unknown")
}

var (
	checkingUpdate = screen{kind: updating, title: "Checking GitHub…", first: "SongFrog " + appVersion(appManifest) + " is installed.", action: "Cancel", style: "secondary", command: endUpdate}
	fetchingUpdate = screen{kind: updating, title: "Downloading update…", first: "Keep Wi-Fi on and leave", second: "the card in your HiBy.", action: "Cancel", style: "secondary", command: endUpdate}
	applyingUpdate = screen{kind: applying, title: "Installing update…", first: "Keep your HiBy on and leave", second: "the card in place."}
	updateDone     = screen{kind: updated, title: "Update installed", first: "Open SongFrog again from", second: "External apps and tap Run.", action: "Return to CompásOS", command: endUpdate}
)

func availableUpdate(current string, r releaseInfo) screen {
	if versionNumber(r.Version) <= versionNumber(current) {
		return screen{kind: updated, title: "You’re up to date", first: "SongFrog " + current + " is installed.", action: "Back", style: "secondary", command: endUpdate}
	}
	return screen{kind: updateOffer, title: "SongFrog " + r.Version, first: fmt.Sprintf("Installed: %s  ·  %.1f MB update", current, float64(r.Bytes)/1e6), second: "Your music, likes and settings", third: "will stay on the card.", action: "Install update", command: installUpdate}
}
func updateIssue(err error) screen {
	title, first, second, third := "Can’t reach GitHub", "Check Wi-Fi and the date", "and time in CompásOS.", ""
	switch {
	case errors.Is(err, errOffline):
		title, first, second, third = "Wi-Fi not connected", "Exit SongFrog and connect to", "Wi-Fi in CompásOS. Then open", "SongFrog and tap Updates."
	case errors.Is(err, errInvalidUpdate):
		title, first, second = "Update not verified", "The download didn’t pass", "verification. Try again later."
	case errors.Is(err, errUpdateStorage):
		title, first, second = "Check the card", "Check free space and app files.", "Use the installer if needed."
	}
	var pe *os.PathError
	if errors.As(err, &pe) {
		title, first, second = "Check the card", "Check the card and free space.", "Use the installer if needed."
	}
	return screen{kind: updateOffer, title: title, first: first, second: second, third: third, problem: true, action: "Try again", command: installUpdate}
}

// Cancellation is allowed while downloading. Once a commit starts, the
// session waits for the short rename sequence even on a signal.
func (p panel) workUpdate(ctx context.Context, s screen, limit time.Duration, job func(context.Context) error) error {
	if e := p.display(s); e != nil {
		return e
	}
	task, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- job(task) }()
	for {
		select {
		case <-task.Done():
			<-done
			return task.Err()
		case k := <-p.input:
			if k == endUpdate || k == quit {
				cancel()
				<-done
				return context.Canceled
			}
		case e := <-done:
			return e
		}
	}
}
func (p panel) updates(ctx context.Context) (bool, error) {
	c := updateClient()
	defer c.CloseIdleConnections()
	current := appVersion(appManifest)
	for ctx.Err() == nil {
		var r releaseInfo
		e := p.workUpdate(ctx, checkingUpdate, 50*time.Second, func(ctx context.Context) error {
			if !wifiReady() {
				return errOffline
			}
			var err error
			r, err = checkRelease(ctx, c)
			return err
		})
		if errors.Is(e, context.Canceled) {
			return false, nil
		}
		s := availableUpdate(current, r)
		if e != nil {
			s = updateIssue(e)
		}
		k, err := p.wait(ctx, s)
		if err != nil || k != installUpdate || s.kind != updateOffer {
			return false, err
		}
		if e != nil {
			continue
		}
		installed, err := p.download(ctx, c, r)
		if installed {
			_, e = p.wait(ctx, updateDone)
			return true, e
		}
		if err == nil || errors.Is(err, context.Canceled) {
			return false, nil
		}
		k, e = p.wait(ctx, updateIssue(err))
		if e != nil || k != installUpdate {
			return false, e
		}
	}
	return true, nil
}
func (p panel) download(ctx context.Context, c *http.Client, r releaseInfo) (bool, error) {
	u := p.update
	dir, e := os.MkdirTemp(u.data, ".songfrog-stage-")
	if e != nil {
		return false, errUpdateStorage
	}
	defer os.RemoveAll(dir)
	e = p.workUpdate(ctx, fetchingUpdate, 4*time.Minute, func(ctx context.Context) error { return stageRelease(ctx, c, r, dir) })
	if e != nil {
		return false, e
	}
	if e = p.display(applyingUpdate); e != nil {
		return false, e
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if e = commitRelease(u.app, dir, u.pending(), installedFiles(), os.Rename); e != nil {
		return false, errUpdateStorage
	}
	return true, nil
}
