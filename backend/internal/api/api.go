// Package api wires HTTP routes, middleware (auth, CSRF, roles, security
// headers) and the live WebSocket channel.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"aspectra.local/aspectrad/internal/apps"
	"aspectra.local/aspectrad/internal/audit"
	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/automation"
	"aspectra.local/aspectrad/internal/backup"
	"aspectra.local/aspectrad/internal/calendar"
	"aspectra.local/aspectrad/internal/cleanup"
	"aspectra.local/aspectrad/internal/docker"
	"aspectra.local/aspectrad/internal/files"
	"aspectra.local/aspectrad/internal/history"
	"aspectra.local/aspectrad/internal/home"
	"aspectra.local/aspectrad/internal/household"
	"aspectra.local/aspectrad/internal/hub"
	"aspectra.local/aspectrad/internal/jobs"
	"aspectra.local/aspectrad/internal/lists"
	"aspectra.local/aspectrad/internal/music"
	"aspectra.local/aspectrad/internal/notify"
	"aspectra.local/aspectrad/internal/photos"
	"aspectra.local/aspectrad/internal/printing"
	"aspectra.local/aspectrad/internal/remotes"
	"aspectra.local/aspectrad/internal/selfupdate"
	"aspectra.local/aspectrad/internal/storage"
	"aspectra.local/aspectrad/internal/store"
	"aspectra.local/aspectrad/internal/system"
	"aspectra.local/aspectrad/internal/tlsmgr"
	"aspectra.local/aspectrad/internal/updates"
	"aspectra.local/aspectrad/internal/uptime"
	"aspectra.local/aspectrad/internal/vm"
	"aspectra.local/aspectrad/internal/weather"
	"aspectra.local/aspectrad/internal/webpush"
)

type Server struct {
	Store      *store.Store
	Auth       *auth.Service
	Audit      *audit.Log
	Hub        *hub.Hub
	Docker     *docker.Client
	Host       *system.Host
	Sampler    *system.Sampler
	Apps       *apps.Manager
	Jobs       *jobs.Manager
	Updates    *updates.Service
	Self       *selfupdate.Service
	Remotes    *remotes.Registry
	Printing   *printing.Service
	Photos     *photos.Service
	Home       *home.Service
	TLS        *tlsmgr.Manager
	Weather    *weather.Service
	Music      *music.Service
	Notify     *notify.Service
	Automation *automation.Engine
	Backup     *backup.Service
	Calendar   *calendar.Service
	Lists      *lists.Service
	Uptime     *uptime.Service
	Files      *files.Service
	SMART      *storage.SMART
	RAID       *storage.RAID
	Shares     *storage.Shares
	UPS        *storage.UPS
	History    *history.Recorder
	Cleanup    *cleanup.Service
	Doorbell   *household.Doorbell
	Chores     *household.Chores
	Meals      *household.Meals
	Price      *household.Price
	Transit    *household.Transit
	Clock      *household.Clock
	Parcels    *household.Parcels
	Push       *webpush.Service
	VMs        *vm.Service
	Sources    *apps.Sources
	DataDir    string // profile pictures and own wallpapers live below <DataDir>/profiles
	HTTPPort   int    // port of the plain listener, for the addresses shown under Remote access
	Static     fs.FS  // built frontend (may be nil in development)

	setupMu sync.Mutex
	remote  atomic.Pointer[remoteCfg] // remote access settings, read on every request
}

type sessKey struct{}

type handler func(w http.ResponseWriter, r *http.Request, s *auth.Session) error

// HTTPError carries a status code to the client.
type HTTPError struct {
	Code int
	Msg  string
}

func (e *HTTPError) Error() string { return e.Msg }

func bad(msg string) error      { return &HTTPError{http.StatusBadRequest, msg} }
func notFound(msg string) error { return &HTTPError{http.StatusNotFound, msg} }
func conflict(msg string) error { return &HTTPError{http.StatusConflict, msg} }

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func ok(w http.ResponseWriter, v any) error { writeJSON(w, http.StatusOK, v); return nil }

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return bad("Ungültige Anfrage: " + err.Error())
	}
	return nil
}

func (s *Server) wrap(h handler, needAuth, needAdmin bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var sess *auth.Session
		if needAuth {
			// guest links: only the routes in guestRoutes. The guest page says so with a header,
			// so it stays a guest even in a browser where a family member is signed in.
			if r.Header.Get("X-Aspectra-Guest") == "1" {
				if guestRoutes[r.Pattern] {
					sess = s.Auth.GuestLookup(r)
				}
			} else if sess = s.Auth.Lookup(r); sess == nil && guestRoutes[r.Pattern] {
				sess = s.Auth.GuestLookup(r)
			}
			if sess == nil {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Nicht angemeldet"})
				return
			}
			if !auth.CheckCSRF(r, sess) {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "CSRF-Prüfung fehlgeschlagen – Seite neu laden"})
				return
			}
			if sess.Guest != nil && !s.guestMay(sess.Guest, r) {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "Nicht Teil dieses Gastzugangs"})
				return
			}
			if needAdmin && !sess.User.IsAdmin() && sess.Guest == nil {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "Nur für Administratoren"})
				return
			}
			r = r.WithContext(auth.WithSession(r.Context(), sess))
		}
		if err := h(w, r, sess); err != nil {
			code := http.StatusInternalServerError
			var he *HTTPError
			var busy jobs.ErrBusy
			var de *docker.APIError
			switch {
			case errors.As(err, &he):
				code = he.Code
			case errors.As(err, &busy):
				code = http.StatusConflict
			case errors.Is(err, system.ErrUnavailable):
				code = http.StatusNotImplemented
			case errors.Is(err, apps.ErrNeedsAck):
				code = http.StatusPreconditionRequired
			case errors.As(err, &de):
				code = de.Status
				if code < 400 {
					code = http.StatusBadGateway
				}
			}
			if code >= 500 {
				slog.Error("request failed", "path", r.URL.Path, "err", err)
			}
			writeJSON(w, code, map[string]string{"error": audit.Scrub(err.Error())})
		}
	}
}

func user(s *auth.Session) string {
	if s == nil {
		return "anonymous"
	}
	return s.User.Username
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if h.Get("Content-Security-Policy") == "" {
			h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; media-src 'self' blob:; style-src 'self' 'unsafe-inline'; connect-src 'self' ws: wss:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	pub := func(p string, h handler) { mux.HandleFunc(p, s.wrap(h, false, false)) }
	usr := func(p string, h handler) { mux.HandleFunc(p, s.wrap(h, true, false)) }
	adm := func(p string, h handler) { mux.HandleFunc(p, s.wrap(h, true, true)) }

	// setup & auth
	pub("GET /api/setup", s.setupStatus)
	pub("POST /api/setup", s.setup)
	pub("POST /api/auth/login", s.login)
	pub("POST /api/auth/totp", s.loginTOTP)
	pub("POST /api/auth/passkey/begin", s.passkeyLoginBegin)
	pub("POST /api/auth/passkey/finish", s.passkeyLoginFinish)
	pub("POST /api/guest/login", s.guestLogin)
	usr("GET /api/guest/board", s.guestBoard)
	usr("GET /api/auth/security", s.getSecurity)
	usr("POST /api/auth/totp/setup", s.totpSetup)
	usr("POST /api/auth/totp/enable", s.totpEnable)
	usr("POST /api/auth/totp/disable", s.totpDisable)
	usr("POST /api/auth/totp/recovery", s.totpRecovery)
	usr("POST /api/auth/passkeys/begin", s.passkeyBegin)
	usr("POST /api/auth/passkeys/finish", s.passkeyFinish)
	usr("DELETE /api/auth/passkeys/{id}", s.passkeyDelete)
	adm("DELETE /api/users/{id}/totp", s.resetTOTP)
	adm("GET /api/guests", s.listGuests)
	adm("POST /api/guests", s.createGuest)
	adm("DELETE /api/guests/{id}", s.deleteGuest)
	usr("POST /api/auth/logout", s.logout)
	usr("GET /api/auth/me", s.me)
	usr("POST /api/auth/password", s.changePassword)
	adm("GET /api/users", s.listUsers)
	adm("POST /api/users", s.createUser)
	adm("DELETE /api/users/{id}", s.deleteUser)
	adm("PUT /api/users/{id}/role", s.setRole)
	adm("PUT /api/users/{id}/password", s.resetPassword)
	usr("GET /api/users/{id}/avatar", s.userAvatar)
	usr("GET /api/access/me", s.accessMe)
	adm("GET /api/access", s.getAccess)
	adm("PUT /api/access", s.putAccess)

	// profile picture & personalization (always the signed-in user's own)
	usr("PUT /api/profile/avatar", s.putAvatar)
	usr("DELETE /api/profile/avatar", s.deleteAvatar)
	usr("GET /api/profile/prefs", s.getPrefs)
	usr("PUT /api/profile/prefs", s.putPrefs)
	usr("GET /api/profile/wallpaper", s.getWallpaper)
	usr("PUT /api/profile/wallpaper", s.putWallpaper)
	usr("DELETE /api/profile/wallpaper", s.deleteWallpaper)
	usr("GET /api/profile/wall", s.getWall)
	usr("PUT /api/profile/wall", s.putWall)
	usr("GET /api/profile/home", s.getHomeBoard)
	if s.Notify != nil {
		adm("GET /api/notify", s.getNotify)
		adm("PUT /api/notify", s.putNotify)
		adm("POST /api/notify/test/{id}", s.testNotify)
	}
	if s.Calendar != nil {
		adm("GET /api/calendar/sources", s.getCalendarSources)
		adm("PUT /api/calendar/sources", s.putCalendarSources)
		usr("GET /api/calendar/events", s.calendarEvents)
		usr("POST /api/calendar/events", s.addCalendarEvent)
	}
	if s.Lists != nil {
		usr("GET /api/lists", s.getLists)
		usr("POST /api/lists", s.createList)
		usr("PATCH /api/lists/{id}", s.updateList)
		usr("DELETE /api/lists/{id}", s.deleteList)
		usr("POST /api/lists/{id}/items", s.addListItem)
		usr("PATCH /api/lists/{id}/items/{item}", s.setListItem)
		usr("DELETE /api/lists/{id}/items/{item}", s.removeListItem)
		usr("POST /api/lists/{id}/clear", s.clearList)
	}
	if s.Files != nil {
		g := func(h handler) handler { return s.gate("files", h) }
		usr("GET /api/files/status", g(s.filesStatus))
		usr("PUT /api/files/config", g(s.filesConfig))
		usr("DELETE /api/files/config", g(s.filesDisconnect))
		usr("POST /api/files/login", g(s.filesLogin))
		usr("POST /api/files/login/poll", g(s.filesLoginPoll))
		usr("GET /api/files/list", g(s.filesList))
		usr("GET /api/files/download", g(s.filesDownload))
		usr("PUT /api/files/upload", g(s.filesUpload))
		usr("POST /api/files/mkdir", g(s.filesMkdir))
		usr("POST /api/files/move", g(s.filesMove))
		usr("POST /api/files/delete", g(s.filesDelete))
		usr("GET /api/files/preview", g(s.filesPreview))
		usr("POST /api/files/share", g(s.filesShare))
	}
	if s.Uptime != nil {
		adm("GET /api/uptime/monitors", s.getUptimeMonitors)
		adm("PUT /api/uptime/monitors", s.putUptimeMonitors)
		usr("GET /api/uptime", s.uptimeStatus)
	}
	if s.Backup != nil {
		adm("GET /api/backup", s.getBackup)
		adm("PUT /api/backup", s.putBackup)
		adm("POST /api/backup/key", s.backupKey)
		adm("POST /api/backup/run", s.runBackup)
		adm("POST /api/backup/check", s.checkBackup)
		adm("GET /api/backup/snapshots", s.backupSnapshots)
		adm("POST /api/backup/restore", s.restoreBackup)
		adm("POST /api/backup/test", s.testBackup)
		adm("POST /api/backup/shares", s.backupShares)
		adm("POST /api/backup/connect", s.connectBackup)
		adm("GET /api/backup/hosts/{id}", s.backupHost)
		adm("POST /api/backup/copy", s.copyBackup)
		adm("GET /api/backup/files", s.backupFiles)
		adm("GET /api/backup/download", s.backupDownload)
		adm("POST /api/backup/points", s.savePoint)
		adm("POST /api/backup/points/{id}/rollback", s.rollbackPoint)
		adm("POST /api/system/restic", s.installRestic)
	}
	if s.Automation != nil {
		adm("GET /api/automations", s.getAutomations)
		adm("PUT /api/automations", s.putAutomations)
		adm("POST /api/automations/{id}/run", s.runAutomation)
	}
	if s.Music != nil {
		usr("GET /api/music/status", s.musicStatus)
		usr("PUT /api/music/navidrome", s.navidromeConnect)
		usr("DELETE /api/music/navidrome", s.navidromeDisconnect)
		usr("GET /api/music/navidrome/playlists", s.navidromePlaylists)
		usr("GET /api/music/navidrome/queue", s.navidromeQueue)
		usr("GET /api/music/navidrome/{kind}/{id}", s.navidromeMedia)
		usr("PUT /api/music/spotify", s.spotifyClient)
		usr("DELETE /api/music/spotify", s.spotifyDisconnect)
		usr("POST /api/music/spotify/login", s.spotifyLogin)
		pub("GET /api/music/spotify/callback", s.spotifyCallback)
		usr("GET /api/music/spotify/player", s.spotifyPlayer)
		usr("POST /api/music/spotify/player/{action}", s.spotifyControl)
		usr("GET /api/music/spotify/devices", s.spotifyDevices)
		usr("GET /api/music/spotify/cover", s.spotifyCover)
	}
	if s.Weather != nil {
		usr("GET /api/weather", s.weather)
		usr("GET /api/weather/search", s.weatherSearch)
	}
	usr("PUT /api/profile/home", s.putHomeBoard)

	// system
	usr("GET /api/system/info", s.systemInfo)
	usr("GET /api/system/stats", s.systemStats)
	adm("GET /api/system/disks", s.disks)
	adm("POST /api/system/disks/{disk}/format", s.formatDisk)
	adm("POST /api/system/packages/{set}", s.installPackages)
	if s.History != nil {
		adm("GET /api/system/history", s.hostHistory)
		adm("GET /api/docker/history", s.containerHistory)
	}
	if s.Chores != nil {
		usr("GET /api/chores", s.getChores)
		usr("PUT /api/chores", s.putChores)
		usr("POST /api/chores/{id}/done", s.choreDone)
		usr("GET /api/meals", s.getMeals)
		usr("PUT /api/meals", s.putMeal)
		usr("GET /api/power/price", s.powerPrice)
		adm("GET /api/power/config", s.getPowerConfig)
		adm("PUT /api/power/config", s.putPowerConfig)
		usr("GET /api/transit/stops", s.transitStops)
		usr("GET /api/transit/departures", s.transitDepartures)
		adm("GET /api/transit/config", s.getTransitConfig)
		adm("PUT /api/transit/config", s.putTransitConfig)
		adm("GET /api/doorbell", s.getDoorbell)
		adm("PUT /api/doorbell", s.putDoorbell)
		adm("POST /api/doorbell/test", s.testDoorbell)
	}
	if s.Clock != nil {
		usr("GET /api/clock", s.getClock)
		usr("POST /api/clock/timers", s.startTimer)
		usr("POST /api/clock/timers/{id}/{action}", s.timerAction)
		usr("PUT /api/clock/alarms", s.putAlarms)
		usr("POST /api/clock/alarms/{id}/{action}", s.alarmAction)
	}
	if s.Parcels != nil {
		usr("GET /api/parcels", s.getParcels)
		usr("POST /api/parcels", s.addParcel)
		usr("POST /api/parcels/find", s.findParcels)
		usr("POST /api/parcels/refresh", s.refreshParcels)
		usr("PATCH /api/parcels/{id}", s.updateParcel)
		usr("DELETE /api/parcels/{id}", s.removeParcel)
		adm("PUT /api/parcels/config", s.putParcelConfig)
	}
	if s.Push != nil {
		usr("GET /api/push", s.pushInfo)
		usr("POST /api/push", s.pushSubscribe)
		usr("DELETE /api/push/{id}", s.pushRemove)
		usr("POST /api/push/{id}/test", s.pushTest)
	}
	if s.VMs != nil {
		adm("GET /api/vms", s.vmInfo)
		adm("POST /api/vms", s.vmCreate)
		adm("PUT /api/vms/{id}", s.vmUpdate)
		adm("POST /api/vms/{id}/{action}", s.vmPower)
		adm("POST /api/vms/{id}/snapshots", s.vmSnapshot)
		adm("POST /api/vms/{id}/clone", s.vmClone)
		adm("POST /api/vms/{id}/move", s.vmMove)
		adm("PUT /api/vms/receive", s.vmReceive)
		adm("PUT /api/vms/iommu", s.vmIOMMU)
		adm("GET /api/vms/{id}/log", s.vmLog)
		adm("DELETE /api/vms/{id}", s.vmDelete)
		adm("POST /api/vms/isos", s.vmISOFromURL)
		adm("PUT /api/vms/isos/{name}", s.vmISOUpload)
		adm("DELETE /api/vms/isos/{name}", s.vmISODelete)
		adm("PUT /api/vms/bridge", s.vmBridge)
		mux.HandleFunc("GET /api/vms/{id}/console", s.vmConsole)
	}
	if s.Cleanup != nil {
		adm("GET /api/docker/cleanup", s.getCleanup)
		adm("PUT /api/docker/cleanup", s.putCleanup)
		adm("POST /api/docker/cleanup/run", s.runCleanup)
	}
	if s.SMART != nil {
		adm("GET /api/storage/smart", s.smartStatus)
		adm("GET /api/storage/arrays", s.arrays)
		adm("POST /api/storage/arrays", s.createArray)
		adm("POST /api/storage/arrays/{dev}/replace", s.replaceArrayDisk)
		adm("POST /api/storage/arrays/{dev}/dissolve", s.dissolveArray)
	}
	if s.Shares != nil {
		adm("GET /api/shares", s.getShares)
		adm("PUT /api/shares", s.putShares)
	}
	if s.UPS != nil {
		adm("GET /api/ups", s.getUPS)
		adm("PUT /api/ups", s.putUPS)
	}
	adm("GET /api/system/network", s.getNetwork)
	adm("PUT /api/system/network", s.putNetwork)
	adm("PUT /api/system/hostname", s.putHostname)
	adm("POST /api/system/power", s.power)
	adm("GET /api/system/logs", s.journal)
	adm("POST /api/system/ffmpeg", s.installFFmpeg)
	adm("GET /api/system/audit", s.auditLog)
	adm("GET /api/remote", s.remoteStatus)
	adm("PUT /api/remote", s.putRemote)
	adm("GET /api/remote/qr", s.remoteQR)
	if s.TLS != nil {
		adm("GET /api/tls", s.tlsStatus)
		adm("PUT /api/tls", s.tlsConfigure)
		adm("PUT /api/tls/custom", s.tlsUpload)
		pub("GET /api/tls/ca.crt", s.tlsCA)
	}
	usr("GET /api/notifications", s.notifications)
	usr("POST /api/notifications/read", s.readNotifications)

	// apps
	usr("GET /api/apps", s.listApps)
	usr("GET /api/apps/{id}", s.getApp)
	usr("GET /api/apps/{id}/icon", s.appIcon)
	usr("GET /api/apps/{id}/screenshots/{n}", s.appScreenshot)
	adm("POST /api/apps/{id}/install", s.installApp)
	adm("POST /api/apps/{id}/uninstall", s.uninstallApp)
	adm("POST /api/apps/{id}/action/{action}", s.appAction)
	adm("PUT /api/apps/{id}/autoupdate", s.appAutoUpdate)
	adm("GET /api/store/sources", s.listSources)
	adm("POST /api/store/sources", s.addSource)
	adm("POST /api/store/sources/{id}/refresh", s.refreshSource)
	adm("DELETE /api/store/sources/{id}", s.removeSource)
	adm("GET /api/backups", s.listBackups)
	adm("DELETE /api/backups/{app}/{name}", s.deleteBackup)

	// jobs & updates
	usr("GET /api/jobs", s.listJobs)
	usr("GET /api/jobs/{id}", s.getJob)
	adm("GET /api/jobs/{id}/log", s.jobLog)
	usr("GET /api/updates", s.getUpdates)
	adm("POST /api/updates/check", s.checkUpdates)
	adm("GET /api/updates/settings", s.getUpdateSettings)
	adm("PUT /api/updates/settings", s.putUpdateSettings)
	adm("POST /api/updates/apps/{id}", s.updateApp)
	adm("POST /api/updates/apps", s.updateAllApps)
	adm("POST /api/updates/docker", s.updateDocker)
	adm("POST /api/updates/system", s.updateSystem)
	adm("POST /api/updates/compose/{name}", s.updateComposeProject)
	adm("POST /api/updates/hosts/{host}/containers/{id}", s.updateHostContainer)
	adm("POST /api/updates/hosts/{host}/agent", s.updateHostAgent)
	adm("POST /api/updates/hosts/{host}/system", s.updateHostSystem)
	adm("POST /api/updates/hosts/{host}/reboot", s.rebootHost)
	adm("GET /api/updates/aspectra", s.selfStatus)
	adm("PUT /api/updates/aspectra/config", s.selfConfig)
	adm("POST /api/updates/aspectra", s.selfApply)

	// docker
	adm("GET /api/desktop/pins", s.getPins)
	adm("PUT /api/desktop/pins", s.putPins)
	adm("GET /api/desktop/containers", s.desktopContainers)
	adm("GET /api/desktop/servers/{id}/stats", s.serverStats)
	adm("GET /api/docker/hosts", s.dockerHosts)
	adm("POST /api/docker/hosts", s.addDockerHost)
	adm("DELETE /api/docker/hosts/{id}", s.removeDockerHost)
	adm("GET /api/docker/info", s.dockerInfo)
	adm("GET /api/docker/containers", s.containers)
	adm("GET /api/docker/logs", s.stackLogs)
	adm("POST /api/docker/stack/{action}", s.stackAction)
	adm("GET /api/docker/containers/{id}", s.container)
	adm("GET /api/docker/containers/{id}/stats", s.containerStats)
	adm("GET /api/docker/containers/{id}/logs", s.containerLogs)
	adm("POST /api/docker/containers/{id}/action/{action}", s.containerAction)
	adm("POST /api/docker/containers/{id}/update", s.updateContainer)
	adm("DELETE /api/docker/containers/{id}", s.removeContainer)
	adm("GET /api/docker/images", s.images)
	adm("POST /api/docker/images/pull", s.pullImage)
	adm("DELETE /api/docker/images/{id}", s.removeImage)
	adm("GET /api/docker/volumes", s.volumes)
	adm("POST /api/docker/volumes", s.createVolume)
	adm("DELETE /api/docker/volumes/{name}", s.removeVolume)
	adm("GET /api/docker/networks", s.networks)
	adm("POST /api/docker/networks", s.createNetwork)
	adm("DELETE /api/docker/networks/{id}", s.removeNetwork)
	adm("GET /api/docker/compose", s.composeProjects)
	adm("POST /api/docker/compose/{name}/adopt", s.adoptCompose)
	adm("POST /api/docker/compose/{name}/release", s.releaseCompose)
	adm("POST /api/docker/compose/{name}/action/{action}", s.composeAction)

	// photos
	usr("GET /api/photos/status", s.gate("photos", s.photosStatus))
	usr("PUT /api/photos/config", s.gate("photos", s.photosConfig))
	usr("DELETE /api/photos/config", s.gate("photos", s.photosDisconnect))
	usr("POST /api/photos/search", s.gate("photos", s.photosSearch))
	usr("GET /api/photos/albums", s.gate("photos", s.photosAlbums))
	usr("POST /api/photos/random", s.gate("photos", s.photosRandom))
	usr("GET /api/photos/albums/{id}", s.gate("photos", s.photosAlbum))
	usr("GET /api/photos/people", s.gate("photos", s.photosPeople))
	usr("GET /api/photos/cities", s.gate("photos", s.photosCities))
	usr("GET /api/photos/map", s.gate("photos", s.photosMap))
	adm("PUT /api/photos/map", s.photosMapConfig)
	usr("GET /api/photos/map/tiles/{layer}/{z}/{x}/{y}", s.gate("photos", s.photosTile))
	usr("GET /api/photos/map/fonts/{stack}/{range}", s.gate("photos", s.photosFont))
	usr("GET /api/photos/assets/{id}", s.gate("photos", s.photosAsset))
	usr("GET /api/photos/media/{kind}/{id}", s.gate("photos", s.photosMedia))
	usr("GET /api/photos/timeline/buckets", s.gate("photos", s.photosBuckets))
	usr("GET /api/photos/timeline/bucket", s.gate("photos", s.photosBucket))
	usr("PUT /api/photos/assets/{id}/favorite", s.gate("photos", s.photosFavorite))
	usr("GET /api/photos/people/{id}/statistics", s.gate("photos", s.photosPersonStats))

	// aspectra Home (Home Assistant)
	if s.Home != nil {
		usr("GET /api/home/status", s.gate("smarthome", s.homeStatus))
		adm("PUT /api/home/config", s.gate("smarthome", s.homeConfig))
		adm("DELETE /api/home/config", s.gate("smarthome", s.homeDisconnect))
		usr("GET /api/home/devices", s.gate("smarthome", s.homeDevices))
		usr("GET /api/home/energy", s.gate("smarthome", s.homeEnergy))
		usr("GET /api/home/people", s.gate("smarthome", s.homePeople))
		adm("GET /api/home/entities", s.homeEntities)
		adm("PUT /api/home/devices", s.gate("smarthome", s.homeDecide))
		adm("PUT /api/home/devices/{id}/options", s.gate("smarthome", s.homeOptions))
		adm("POST /api/home/entities/{entity}/call", s.gate("smarthome", s.homeCall))
		usr("GET /api/home/camera/{entity}/{mode}", s.gate("smarthome", s.homeCamera))
		usr("GET /api/home/floorplan", s.gate("smarthome", s.getFloorplan))
		adm("PUT /api/home/floorplan", s.gate("smarthome", s.putFloorplan))
		usr("GET /api/home/pins", s.gate("smarthome", s.homeGetPins))
		usr("PUT /api/home/pins", s.gate("smarthome", s.homePutPins))
	}

	// aspectra Printing: its own API under /api/printing (login checked here, roles inside)
	if s.Printing != nil {
		ph := s.Printing.Handler(printing.Auth{
			IsAdmin: func(r *http.Request) bool {
				sess, _ := r.Context().Value(sessKey{}).(*auth.Session)
				return sess != nil && sess.User.IsAdmin()
			},
			User: func(r *http.Request) string {
				sess, _ := r.Context().Value(sessKey{}).(*auth.Session)
				return user(sess)
			},
			Audit: func(u, action, target string, err error) { s.Audit.Record(u, action, target, err, "") },
		})
		mux.HandleFunc("/api/printing/", s.wrap(func(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
			if !s.allowed(sess, "printing") {
				return &HTTPError{http.StatusForbidden, "Diese App ist für dich nicht freigegeben"}
			}
			ph.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), sessKey{}, sess)))
			return nil
		}, true, false))
	}

	mux.HandleFunc("GET /api/ws", s.ws)
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]string{"status": "ok", "version": s.Host.Version})
	})
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Unbekannter Endpunkt"})
	})
	if s.Static != nil {
		mux.Handle("/", spa(s.Static))
	}
	return securityHeaders(s.localOnly(mux))
}

// spa serves the built frontend and falls back to index.html for client routes.
func spa(static fs.FS) http.Handler {
	files := http.FileServer(http.FS(static))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p != "" {
			if f, err := static.Open(p); err == nil {
				f.Close()
				if strings.HasPrefix(p, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else if p == "sw.js" || p == "manifest.webmanifest" {
					w.Header().Set("Cache-Control", "no-cache")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-cache")
		b, err := fs.ReadFile(static, "index.html")
		if err != nil {
			http.Error(w, "Frontend nicht gebaut", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(b)
	})
}

// ws streams hub events to an authenticated browser.
func (s *Server) ws(w http.ResponseWriter, r *http.Request) {
	sess := s.Auth.Lookup(r)
	if sess == nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	c, err := websocket.Accept(w, r, nil) // default: same-origin check
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx := c.CloseRead(r.Context())
	ch, unsub := s.Hub.Subscribe()
	defer unsub()
	send := func(b []byte) error {
		wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		return c.Write(wctx, websocket.MessageText, b)
	}
	init, _ := json.Marshal(hub.Event{Type: "hello", Data: map[string]any{"stats": s.Sampler.Last(), "jobs": s.Jobs.Active()}})
	if send(init) != nil {
		return
	}
	// live events of apps the user may not open are not sent
	blocked := func() map[string]bool {
		return map[string]bool{"home": !s.allowed(sess, "smarthome"), "printer": !s.allowed(sess, "printing")}
	}
	block := blocked()
	// re-validate the session periodically so logouts/password changes end the stream
	check := time.NewTicker(30 * time.Second)
	defer check.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-check.C:
			if s.Auth.Lookup(r) == nil {
				c.Close(websocket.StatusPolicyViolation, "session ended")
				return
			}
			block = blocked()
		case b := <-ch:
			if block["home"] && bytes.HasPrefix(b, []byte(`{"type":"home"`)) || block["printer"] && bytes.HasPrefix(b, []byte(`{"type":"printer"`)) {
				continue
			}
			if send(b) != nil {
				return
			}
		}
	}
}
