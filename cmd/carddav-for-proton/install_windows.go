package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/lafontaj/carddav-for-proton/control"
	"github.com/lafontaj/carddav-for-proton/i18n"
	"github.com/lafontaj/carddav-for-proton/ui"
)

// What installation writes, all in the user's own folders and registry,
// without the rights of an administrator:
//
//	%LOCALAPPDATA%\Programs\carddav-for-proton\    the two programs, mesa\ and the icon
//	HKCU\…\CurrentVersion\Run  carddav-for-proton-service    the service at sign-in
//	HKCU\…\CurrentVersion\Run  carddav-for-proton            the tray icon at sign-in
//	HKCU\Environment  Path                                   the folder of the programs
//	<Start menu>\Programs\Proton contacts for Thunderbird.lnk
//	<Desktop>\Proton contacts for Thunderbird.lnk
//
// The service is the window's program started with "serve": it opens no
// console. Windows has no systemd to stop it: the window asks it to stop
// through the control channel.

const (
	windowName   = "carddav-for-proton-window.exe"
	iconFile     = "carddav-for-proton.ico"
	runKey       = `Software\Microsoft\Windows\CurrentVersion\Run`
	runService   = "carddav-for-proton-service"
	runTray      = "carddav-for-proton"
	shortcutName = "Proton contacts for Thunderbird.lnk"
)

// installer puts the program in place for the user.
type installer struct {
	// dir is where the programs are installed; source, the folder of
	// the programs running this window.
	dir, source         string
	menuDir, desktopDir string
	icon                []byte
}

func newInstaller() (ui.Installer, error) {
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return nil, errors.New("LOCALAPPDATA is not set")
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	menu, err := windows.KnownFolderPath(windows.FOLDERID_Programs, 0)
	if err != nil {
		return nil, err
	}
	desktop, err := windows.KnownFolderPath(windows.FOLDERID_Desktop, 0)
	if err != nil {
		return nil, err
	}
	return &installer{
		dir:        filepath.Join(local, "Programs", "carddav-for-proton"),
		source:     programDir(self),
		menuDir:    menu,
		desktopDir: desktop,
		icon:       ui.IconPNG(),
	}, nil
}

func (in *installer) consolePath() string  { return filepath.Join(in.dir, cliName) }
func (in *installer) windowPath() string   { return filepath.Join(in.dir, windowName) }
func (in *installer) iconPath() string     { return filepath.Join(in.dir, iconFile) }
func (in *installer) menuPath() string     { return filepath.Join(in.menuDir, shortcutName) }
func (in *installer) shortcutPath() string { return filepath.Join(in.desktopDir, shortcutName) }

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// hidden keeps a console program from opening a console when this
// window starts it.
func hidden(cmd *exec.Cmd) *exec.Cmd {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd
}

// State tells what is installed.
func (in *installer) State() ui.InstallState {
	st := ui.InstallState{ProgramPath: in.consolePath()}
	if exists(in.consolePath()) && exists(in.windowPath()) {
		st.ProgramInstalled = true
		st.ProgramCurrent = in.source == in.dir ||
			(sameContent(filepath.Join(in.source, cliName), in.consolePath()) &&
				sameContent(filepath.Join(in.source, windowName), in.windowPath()))
		// The installed program words its own version: the window's
		// file, the one the service runs, so that the versions shown
		// match when they are the same.
		if out, err := hidden(exec.Command(in.windowPath(), "version")).Output(); err == nil {
			st.ProgramVersion = strings.TrimSpace(string(out))
		}
	}
	st.Service = runValue(runService) != ""
	st.ServiceActive = serviceAnswers()
	st.Autostart = runValue(runTray) != ""
	st.Menu = exists(in.menuPath())
	st.Desktop = exists(in.shortcutPath())
	return st
}

// sameContent tells whether two files hold the same bytes.
func sameContent(a, b string) bool {
	ha, errA := fileSum(a)
	hb, errB := fileSum(b)
	return errA == nil && errB == nil && bytes.Equal(ha, hb)
}

func fileSum(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil, err
	}
	return h.Sum(nil), nil
}

// InstallProgram copies the programs running this window, and Mesa when
// it is next to them, into the folder of the installed program; adds
// that folder to the user's Path; then restarts the service if it runs.
func (in *installer) InstallProgram() error {
	if in.source == in.dir {
		return nil
	}
	removeLeftovers(in.dir)
	removeLeftovers(filepath.Join(in.dir, mesaFolder))
	for _, name := range []string{cliName, windowName} {
		if err := placeFile(filepath.Join(in.source, name), filepath.Join(in.dir, name)); err != nil {
			return err
		}
	}
	if exists(filepath.Join(in.source, mesaFolder)) {
		for _, name := range mesaFiles {
			if err := placeFile(filepath.Join(in.source, mesaFolder, name), filepath.Join(in.dir, mesaFolder, name)); err != nil {
				return err
			}
		}
	}
	// The licences go with the copies they cover, when the folder the
	// window runs from holds them, as the release's zip does.
	for _, name := range []string{"LICENSE", filepath.Join(mesaFolder, "LICENSES.txt")} {
		if exists(filepath.Join(in.source, name)) {
			if err := placeFile(filepath.Join(in.source, name), filepath.Join(in.dir, name)); err != nil {
				return err
			}
		}
	}
	if err := in.installIcon(); err != nil {
		return err
	}
	if err := addToPath(in.dir); err != nil {
		return err
	}
	if runValue(runService) != "" && serviceAnswers() {
		if err := in.RestartService(); err != nil {
			return err
		}
	}
	// The service now runs the new program: the files set aside are
	// free, unless this window runs one of them; that one waits for the
	// next installation.
	removeLeftovers(in.dir)
	removeLeftovers(filepath.Join(in.dir, mesaFolder))
	// The window's link in the mesa folder still names the old program:
	// the window makes it again when it needs it. One that runs stays.
	_ = os.Remove(filepath.Join(in.dir, mesaFolder, windowName))
	return nil
}

// placeFile copies src to dst. Windows refuses to write over a program
// that runs, but lets it be renamed: the file in place is set aside as
// .old, and removed at the next installation.
func placeFile(src, dst string) error {
	if sameContent(src, dst) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".new"
	if err := copyFile(src, tmp); err != nil {
		return err
	}
	if exists(dst) {
		aside := fmt.Sprintf("%s.%d.old", dst, time.Now().UnixNano())
		if err := os.Rename(dst, aside); err != nil {
			os.Remove(tmp)
			return err
		}
	}
	return os.Rename(tmp, dst)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	return out.Close()
}

// removeLeftovers removes the files set aside by earlier installations;
// one still in use stays for the next time.
func removeLeftovers(dir string) {
	old, _ := filepath.Glob(filepath.Join(dir, "*.old"))
	for _, path := range old {
		_ = os.Remove(path)
	}
}

// installIcon writes the icon of the shortcuts: Windows reads a PNG
// image wrapped in an icon file.
func (in *installer) installIcon() error {
	return writeIfChanged(in.iconPath(), icoFromPNG(in.icon))
}

func writeIfChanged(path string, data []byte) error {
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// icoFromPNG wraps a PNG image in an icon file of one image.
func icoFromPNG(png []byte) []byte {
	size := func(at int) byte {
		if len(png) < at+4 {
			return 0
		}
		v := binary.BigEndian.Uint32(png[at:])
		if v >= 256 {
			return 0 // 0 means 256 or more
		}
		return byte(v)
	}
	var b bytes.Buffer
	_ = binary.Write(&b, binary.LittleEndian, [3]uint16{0, 1, 1})
	b.Write([]byte{size(16), size(20), 0, 0})
	_ = binary.Write(&b, binary.LittleEndian, [2]uint16{1, 32})
	_ = binary.Write(&b, binary.LittleEndian, [2]uint32{uint32(len(png)), 22})
	b.Write(png)
	return b.Bytes()
}

func (in *installer) requireProgram() error {
	if !exists(in.consolePath()) || !exists(in.windowPath()) {
		return errors.New(i18n.T("install the program first"))
	}
	return nil
}

// runValue returns a value of the user's Run key; empty when absent.
func runValue(name string) string {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, err := k.GetStringValue(name)
	if err != nil {
		return ""
	}
	return v
}

// setRun writes a value of the user's Run key, or removes it.
func setRun(name, command string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if command == "" {
		if err := k.DeleteValue(name); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	return k.SetStringValue(name, command)
}

// serviceAnswers tells whether a service answers on the control channel.
func serviceAnswers() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := control.NewClient(control.UnixDialer(controlSocketPath())).Status(ctx)
	return err == nil
}

// waitService waits until the service answers, or stops answering.
func waitService(answering bool) bool {
	for i := 0; i < 30; i++ {
		if serviceAnswers() == answering {
			return true
		}
		time.Sleep(500 * time.Millisecond)
	}
	return false
}

// SetService starts the service at each sign-in, and now; or stops it.
func (in *installer) SetService(on bool) error {
	if !on {
		if err := setRun(runService, ""); err != nil {
			return err
		}
		return stopService()
	}
	if err := in.requireProgram(); err != nil {
		return err
	}
	if err := setRun(runService, `"`+in.windowPath()+`" serve`); err != nil {
		return err
	}
	if serviceAnswers() {
		return nil
	}
	return in.StartService()
}

// StartService starts the installed service, without a console.
func (in *installer) StartService() error {
	if err := in.requireProgram(); err != nil {
		return err
	}
	cmd := hidden(exec.Command(in.windowPath(), "serve"))
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	if !waitService(true) {
		return errors.New(i18n.T("the service did not answer after starting"))
	}
	return nil
}

// stopService asks the running service to stop, and waits for it.
func stopService() error {
	if !serviceAnswers() {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := control.NewClient(control.UnixDialer(controlSocketPath())).Stop(ctx); err != nil {
		return err
	}
	if !waitService(false) {
		return errors.New(i18n.T("the service did not stop"))
	}
	return nil
}

// RestartService stops the service, then starts the installed one.
func (in *installer) RestartService() error {
	if err := stopService(); err != nil {
		return err
	}
	return in.StartService()
}

// SetAutostart puts the tray icon at sign-in.
func (in *installer) SetAutostart(on bool) error {
	if !on {
		return setRun(runTray, "")
	}
	if err := in.requireProgram(); err != nil {
		return err
	}
	return setRun(runTray, `"`+in.windowPath()+`" --tray`)
}

// SetMenu adds the entry to the Start menu.
func (in *installer) SetMenu(on bool) error {
	return in.setShortcut(in.menuPath(), on)
}

// SetDesktop puts a shortcut on the desktop.
func (in *installer) SetDesktop(on bool) error {
	return in.setShortcut(in.shortcutPath(), on)
}

// setShortcut writes or removes a shortcut to the window. A shortcut is
// written by Windows itself, through PowerShell; the values travel in
// variables of the environment, which spares any quoting.
func (in *installer) setShortcut(path string, on bool) error {
	if !on {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := in.requireProgram(); err != nil {
		return err
	}
	if err := in.installIcon(); err != nil {
		return err
	}
	const script = `$s = (New-Object -ComObject WScript.Shell).CreateShortcut($env:CDP_LINK); ` +
		`$s.TargetPath = $env:CDP_TARGET; $s.WorkingDirectory = $env:CDP_DIR; ` +
		`$s.IconLocation = $env:CDP_ICON; $s.Description = $env:CDP_DESCRIPTION; $s.Save()`
	cmd := hidden(exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script))
	cmd.Env = append(os.Environ(),
		"CDP_LINK="+path,
		"CDP_TARGET="+in.windowPath(),
		"CDP_DIR="+in.dir,
		"CDP_ICON="+in.iconPath(),
		"CDP_DESCRIPTION="+i18n.T("Proton contacts in Thunderbird, through a local CardDAV service"),
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// addToPath adds dir to the user's Path, so that the commands of the
// program work in any new terminal, and tells the open programs.
func addToPath(dir string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, "Environment", registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	path, kind, err := k.GetStringValue("Path")
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	for _, part := range strings.Split(path, ";") {
		if strings.EqualFold(strings.TrimRight(part, `\`), dir) {
			return nil
		}
	}
	if path != "" && !strings.HasSuffix(path, ";") {
		path += ";"
	}
	path += dir
	if kind == registry.EXPAND_SZ {
		err = k.SetExpandStringValue("Path", path)
	} else {
		err = k.SetStringValue("Path", path)
	}
	if err != nil {
		return err
	}
	announceEnvironment()
	return nil
}

// announceEnvironment tells the open programs, Explorer among them, that
// the user's variables changed; terminals opened afterwards see them.
func announceEnvironment() {
	const (
		broadcast       = 0xFFFF
		settingChange   = 0x001A
		abortIfHung     = 0x0002
		timeoutMillisec = 5000
	)
	env, _ := windows.UTF16PtrFromString("Environment")
	var result uintptr
	_, _, _ = user32.NewProc("SendMessageTimeoutW").Call(broadcast, settingChange, 0,
		uintptr(unsafe.Pointer(env)), abortIfHung, timeoutMillisec, uintptr(unsafe.Pointer(&result)))
}

// Uninstall stops the service and removes what installation put in
// place: the service and the icon at sign-in, the shortcuts, the folder
// of the programs in the Path, and the programs; with withData, the
// user's data too.
func (in *installer) Uninstall(withData bool) ([]string, error) {
	for _, off := range []func(bool) error{in.SetService, in.SetAutostart, in.SetMenu, in.SetDesktop} {
		if err := off(false); err != nil {
			return nil, err
		}
	}
	var notes []string
	if withData {
		n, err := removeData()
		notes = n
		if err != nil {
			return notes, err
		}
	}
	if err := removeFromPath(in.dir); err != nil {
		return notes, err
	}
	return notes, in.removeProgram()
}

// removeProgram removes the folder of the programs. A program that runs
// from it, as this one may, cannot be removed by itself: the folder is
// then removed by PowerShell once this process has ended.
func (in *installer) removeProgram() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	inside := strings.HasPrefix(strings.ToLower(self), strings.ToLower(in.dir)+`\`)
	if !inside {
		return os.RemoveAll(in.dir)
	}
	const script = `Wait-Process -Id $env:CDP_PID -ErrorAction SilentlyContinue; ` +
		`Start-Sleep -Milliseconds 500; ` +
		`Remove-Item -LiteralPath $env:CDP_DIR -Recurse -Force -ErrorAction SilentlyContinue`
	cmd := hidden(exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script))
	cmd.Env = append(os.Environ(), fmt.Sprintf("CDP_PID=%d", os.Getpid()), "CDP_DIR="+in.dir)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// removeFromPath takes dir out of the user's Path.
func removeFromPath(dir string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, "Environment", registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}
	defer k.Close()
	path, kind, err := k.GetStringValue("Path")
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}
	var kept []string
	removed := false
	for _, part := range strings.Split(path, ";") {
		if strings.EqualFold(strings.TrimRight(part, `\`), dir) {
			removed = true
			continue
		}
		kept = append(kept, part)
	}
	if !removed {
		return nil
	}
	path = strings.Join(kept, ";")
	if kind == registry.EXPAND_SZ {
		err = k.SetExpandStringValue("Path", path)
	} else {
		err = k.SetStringValue("Path", path)
	}
	if err != nil {
		return err
	}
	announceEnvironment()
	return nil
}
