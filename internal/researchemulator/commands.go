// Package researchemulator provides launch commands for disposable Linux AVD experiments.
package researchemulator

import (
	"net"
	"os"
	"os/exec"
)

func ListenADB(port int) (*net.TCPListener, error) {
	return net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
}

// ADBCommand gives the server a listener already owned by this experiment.
func ADBCommand(adb string, socket *os.File) *exec.Cmd {
	cmd := exec.Command(adb, "-L", "acceptfd:3", "server", "nodaemon")
	cmd.ExtraFiles = []*os.File{socket}
	return cmd
}

type Startup struct {
	DelayADB      bool
	BootAnimation bool
}

// EmulatorCommand uses the common headless options. Each experiment supplies
// the remaining hardware and graphics settings.
func EmulatorCommand(emulator, avd string, options ...string) *exec.Cmd {
	return Startup{}.Command(emulator, avd, options...)
}

func (startup Startup) Command(emulator, avd string, options ...string) *exec.Cmd {
	args := []string{"-avd", avd, "-port", "5554", "-no-window", "-no-audio", "-no-snapshot"}
	if !startup.BootAnimation {
		args = append(args, "-no-boot-anim")
	}
	if startup.DelayADB {
		args = append(args, "-delay-adb")
	}
	args = append(args, "-accel", "on")
	return exec.Command(emulator, append(args, options...)...)
}
