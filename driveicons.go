package main

import (
	"errors"
	"log"
	"path/filepath"
	"sync"

	"wintp/internal/driveicon"
	"wintp/internal/mount"
	"wintp/internal/store"
	"wintp/internal/ui"
)

// driveIcons shows each mounted wintp drive with its own icon in Explorer:
// the style the user picked, or by default a tile in the sidebar badge
// colour. Icons are set while a drive is mounting or mounted and removed
// otherwise.
type driveIcons struct {
	mgr *driveicon.Manager

	mu      sync.Mutex
	applied map[string]appliedIcon // connection ID -> icon currently set
}

type appliedIcon struct {
	letter string
	spec   driveicon.Spec
}

func newDriveIcons(appDir string) *driveIcons {
	d := &driveIcons{
		mgr:     &driveicon.Manager{Dir: filepath.Join(appDir, "icons")},
		applied: map[string]appliedIcon{},
	}
	// Icons left behind if wintp was killed while drives were mounted.
	d.mgr.ClearAll()
	return d
}

// update makes connID's drive icon match conn (nil if it was deleted) and
// its mount state. It is cheap to call when nothing changed.
func (d *driveIcons) update(connID string, conn *store.Connection, s mount.State) {
	d.mu.Lock()
	defer d.mu.Unlock()
	cur, had := d.applied[connID]
	active := conn != nil && (s == mount.StateMounting || s == mount.StateMounted)
	var want appliedIcon
	if active {
		want = appliedIcon{conn.DriveLetter, ui.DriveIconSpec(conn, connID == phoneDriveID)}
	}
	if had && active && cur == want {
		return
	}
	if had && (!active || cur.letter != want.letter) {
		if err := d.mgr.Clear(cur.letter); err != nil {
			log.Printf("drive icon %s: clear: %v", cur.letter, err)
		}
	}
	delete(d.applied, connID)
	if !active {
		return
	}
	if err := d.mgr.Set(want.letter, connID, want.spec); err != nil {
		log.Printf("drive icon %s: %v", want.letter, err)
		return
	}
	d.applied[connID] = want
}

// importImage keeps a copy of a user-picked icon image.
func (d *driveIcons) importImage(path string) (string, error) { return d.mgr.Import(path) }

// clearAll removes every icon wintp set (on exit).
func (d *driveIcons) clearAll() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.mgr.ClearAll()
	clear(d.applied)
}

// refreshIcon re-applies a connection's icon after its settings changed.
func (c *coordinator) refreshIcon(id string) {
	conn, _ := c.store.Get(id)
	c.icons.update(id, conn, c.sv.MountStatus(id).State)
}

// ImportIcon implements ui.PhoneController.
func (c *coordinator) ImportIcon(path string) (string, error) { return c.icons.importImage(path) }

// PhoneDriveIcon implements ui.PhoneController.
func (c *coordinator) PhoneDriveIcon() ui.IconChoice {
	if conn, ok := c.store.Get(phoneDriveID); ok {
		return ui.IconChoiceFrom(conn.Config)
	}
	return ui.IconChoice{}
}

// SetPhoneDriveIcon implements ui.PhoneController.
func (c *coordinator) SetPhoneDriveIcon(choice ui.IconChoice) error {
	conn, ok := c.store.Get(phoneDriveID)
	if !ok {
		return errors.New("set up the phone drive first")
	}
	choice.WriteConfig(conn.Config)
	if err := c.store.Update(conn); err != nil {
		return err
	}
	c.refreshIcon(phoneDriveID)
	return nil
}
