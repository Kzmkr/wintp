package ui

import (
	"log"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"

	"wintp/internal/sshconfig"
)

// sshConfigPicker returns a dropdown of the hosts in ~/.ssh/config that
// fills the SFTP form on selection, or nil when there are none. The file is
// re-read each time so edits show up without restarting wintp.
func (mw *MainWindow) sshConfigPicker() fyne.CanvasObject {
	hosts, err := sshconfig.LoadDefault()
	if err != nil {
		log.Printf("ssh config: %v", err)
	}
	if len(hosts) == 0 {
		return nil
	}

	byAlias := make(map[string]sshconfig.Host, len(hosts))
	aliases := make([]string, 0, len(hosts))
	for _, h := range hosts {
		byAlias[h.Alias] = h
		aliases = append(aliases, h.Alias)
	}

	sel := widget.NewSelect(aliases, func(alias string) {
		h, ok := byAlias[alias]
		if !ok {
			return
		}
		set := func(key, val string) {
			if e, ok := mw.providerFields[key]; ok && val != "" {
				e.SetText(val)
			}
		}
		set("host", h.HostName)
		port := h.Port
		if port == "" {
			port = "22"
		}
		set("port", port)
		set("user", h.User)
		set("key_file", h.IdentityFile)
		if strings.TrimSpace(mw.nameEntry.Text) == "" {
			mw.nameEntry.SetText(h.Alias)
		}
	})
	sel.PlaceHolder = "Choose a host…"
	return field("Load from SSH config", sel)
}
