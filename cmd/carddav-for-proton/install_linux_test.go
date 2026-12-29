package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// testInstaller works in temporary folders and records the commands it
// would run, answering as a session where nothing runs yet.
func testInstaller(t *testing.T) (*installer, *[]string) {
	t.Helper()
	dir := t.TempDir()
	self := filepath.Join(dir, "build", "carddav-for-proton")
	if err := os.MkdirAll(filepath.Dir(self), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(self, []byte("program v2"), 0o755); err != nil {
		t.Fatal(err)
	}
	var calls []string
	in := &installer{
		home:       filepath.Join(dir, "home"),
		configHome: filepath.Join(dir, "home", ".config"),
		dataHome:   filepath.Join(dir, "home", ".local", "share"),
		desktopDir: filepath.Join(dir, "home", "Bureau"),
		userName:   "user1",
		self:       self,
		icon:       []byte("png"),
		run: func(name string, args ...string) (string, error) {
			calls = append(calls, name+" "+strings.Join(args, " "))
			if name == "loginctl" {
				return "no", nil
			}
			if strings.HasSuffix(name, "/carddav-for-proton") {
				return "0.1.0 (test)", nil
			}
			return "inactive", nil
		},
	}
	return in, &calls
}

func ran(calls []string, want string) bool {
	for _, c := range calls {
		if c == want {
			return true
		}
	}
	return false
}

func TestNothingInstalledAtFirst(t *testing.T) {
	in, _ := testInstaller(t)
	st := in.State()
	if st.ProgramInstalled || st.Service || st.Autostart || st.Menu || st.Desktop {
		t.Fatalf("%+v", st)
	}
	if !st.LingerKnown || st.Linger || st.LingerCommand != "sudo loginctl enable-linger user1" {
		t.Fatalf("linger: %+v", st)
	}
}

func TestEverythingNeedsTheProgramFirst(t *testing.T) {
	in, _ := testInstaller(t)
	for name, set := range map[string]func(bool) error{
		"service": in.SetService, "autostart": in.SetAutostart, "menu": in.SetMenu, "desktop": in.SetDesktop,
	} {
		if err := set(true); err == nil {
			t.Errorf("%s installed without the program", name)
		}
	}
}

func TestInstallProgram(t *testing.T) {
	in, _ := testInstaller(t)
	if err := in.InstallProgram(); err != nil {
		t.Fatal(err)
	}
	st := in.State()
	if !st.ProgramInstalled || !st.ProgramCurrent || st.ProgramVersion != "0.1.0 (test)" {
		t.Fatalf("%+v", st)
	}
	info, err := os.Stat(in.programPath())
	if err != nil || info.Mode().Perm() != 0o755 {
		t.Fatalf("%v %v", info, err)
	}

	// Another build is told apart from the installed one.
	if err := os.WriteFile(in.self, []byte("program v3"), 0o755); err != nil {
		t.Fatal(err)
	}
	if st := in.State(); st.ProgramCurrent {
		t.Fatal("a different program reported as the installed one")
	}
}

func TestServiceUnit(t *testing.T) {
	in, calls := testInstaller(t)
	if err := in.InstallProgram(); err != nil {
		t.Fatal(err)
	}
	if err := in.SetService(true); err != nil {
		t.Fatal(err)
	}
	unit, err := os.ReadFile(in.unitPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ExecStart=%h/.local/bin/carddav-for-proton serve", "Restart=on-failure", "WantedBy=default.target"} {
		if !strings.Contains(string(unit), want) {
			t.Errorf("unit lacks %q", want)
		}
	}
	if !ran(*calls, "systemctl --user daemon-reload") || !ran(*calls, "systemctl --user enable --now carddav-for-proton.service") {
		t.Fatalf("calls: %v", *calls)
	}

	if err := in.SetService(false); err != nil {
		t.Fatal(err)
	}
	if exists(in.unitPath()) || !ran(*calls, "systemctl --user disable --now carddav-for-proton.service") {
		t.Fatalf("not removed; calls: %v", *calls)
	}
}

func TestDesktopFiles(t *testing.T) {
	in, calls := testInstaller(t)
	if err := in.InstallProgram(); err != nil {
		t.Fatal(err)
	}
	for _, set := range []func(bool) error{in.SetAutostart, in.SetMenu, in.SetDesktop} {
		if err := set(true); err != nil {
			t.Fatal(err)
		}
	}

	auto, _ := os.ReadFile(in.autostartPath())
	if !strings.Contains(string(auto), "Exec="+in.programPath()+" --tray\n") {
		t.Fatalf("autostart:\n%s", auto)
	}
	menu, _ := os.ReadFile(in.menuPath())
	if !strings.Contains(string(menu), "Exec="+in.programPath()+"\n") || !strings.Contains(string(menu), "Categories=Network;") {
		t.Fatalf("menu:\n%s", menu)
	}
	info, err := os.Stat(in.shortcutPath())
	if err != nil || info.Mode().Perm()&0o100 == 0 {
		t.Fatal("shortcut not executable")
	}
	if !exists(in.iconPath()) || !ran(*calls, "gio set "+in.shortcutPath()+" metadata::trusted true") {
		t.Fatalf("icon or trust mark missing; calls: %v", *calls)
	}

	st := in.State()
	if !st.Autostart || !st.Menu || !st.Desktop {
		t.Fatalf("%+v", st)
	}
	for _, set := range []func(bool) error{in.SetAutostart, in.SetMenu, in.SetDesktop} {
		if err := set(false); err != nil {
			t.Fatal(err)
		}
	}
	if st := in.State(); st.Autostart || st.Menu || st.Desktop {
		t.Fatalf("not removed: %+v", st)
	}
}

// Installing a new version updates the icon the launchers show.
func TestNewVersionUpdatesTheIcon(t *testing.T) {
	in, _ := testInstaller(t)
	if err := in.InstallProgram(); err != nil {
		t.Fatal(err)
	}
	if err := in.SetMenu(true); err != nil {
		t.Fatal(err)
	}
	in.icon = []byte("new png")
	if err := os.WriteFile(in.self, []byte("program v3"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := in.InstallProgram(); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(in.iconPath())
	if string(got) != "new png" {
		t.Fatalf("icon %q", got)
	}
}

// Uninstalling removes everything installation put in place, and keeps
// the user's data unless asked.
func TestUninstallRemovesWhatInstallationPut(t *testing.T) {
	in, calls := testInstaller(t)
	if err := installAndSetUpForTest(in); err != nil {
		t.Fatal(err)
	}
	for _, set := range []func(bool) error{in.SetDesktop} {
		if err := set(true); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := in.Uninstall(false); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{in.programPath(), in.unitPath(), in.autostartPath(), in.menuPath(), in.shortcutPath(), in.iconPath()} {
		if exists(path) {
			t.Errorf("%s left behind", path)
		}
	}
	if !ran(*calls, "systemctl --user disable --now carddav-for-proton.service") {
		t.Fatalf("service not stopped; calls: %v", *calls)
	}
	if st := in.State(); st.ProgramInstalled || st.Service || st.Autostart || st.Menu || st.Desktop {
		t.Fatalf("%+v", st)
	}
}

// installAndSetUpForTest installs as a first installation from the
// window does: the program, the service, the icon at login and the menu.
func installAndSetUpForTest(in *installer) error {
	if err := in.InstallProgram(); err != nil {
		return err
	}
	for _, on := range []func(bool) error{in.SetService, in.SetAutostart, in.SetMenu} {
		if err := on(true); err != nil {
			return err
		}
	}
	return nil
}
