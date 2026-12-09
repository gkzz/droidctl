package researchemulator

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestADBCommand(t *testing.T) {
	dir := t.TempDir()
	socket, err := os.Create(filepath.Join(dir, "listener"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := socket.Close(); err != nil {
			t.Error(err)
		}
	})

	adb := filepath.Join(dir, "adb")
	cmd := ADBCommand(adb, socket)
	wantArgs := []string{adb, "-L", "acceptfd:3", "server", "nodaemon"}
	if !slices.Equal(cmd.Args, wantArgs) {
		t.Errorf("Args = %q, want %q", cmd.Args, wantArgs)
	}
	wantFiles := []*os.File{socket}
	if !slices.Equal(cmd.ExtraFiles, wantFiles) {
		t.Errorf("ExtraFiles = %v, want only the supplied file at child fd 3 (%v)", cmd.ExtraFiles, socket)
	}
}

func TestEmulatorCommand(t *testing.T) {
	emulator := filepath.Join(t.TempDir(), "emulator")
	cmd := EmulatorCommand(emulator, "research-avd",
		"-gpu", "swiftshader_indirect", "-cores", "4", "-memory", "2048")
	wantArgs := []string{
		emulator, "-avd", "research-avd", "-port", "5554",
		"-no-window", "-no-audio", "-no-snapshot", "-no-boot-anim", "-accel", "on",
		"-gpu", "swiftshader_indirect", "-cores", "4", "-memory", "2048",
	}
	if !slices.Equal(cmd.Args, wantArgs) {
		t.Errorf("Args = %q, want %q", cmd.Args, wantArgs)
	}
	if len(cmd.ExtraFiles) != 0 {
		t.Errorf("ExtraFiles = %v, want no extra files", cmd.ExtraFiles)
	}
}
