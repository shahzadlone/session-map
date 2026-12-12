package sessionmap

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"
	"unsafe"

	"github.com/shahzadlone/session-map/internal/nativepicker"
)

func ioctl(fd uintptr, req uintptr, p unsafe.Pointer) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(p))
	if errno != 0 {
		return errno
	}
	return nil
}

type screenSize struct{ rows, cols, x, y uint16 }

func terminalSize(fd uintptr) (int, int, error) {
	var sz screenSize
	err := ioctl(fd, syscall.TIOCGWINSZ, unsafe.Pointer(&sz))
	return int(sz.rows), int(sz.cols), err
}

type pollFD struct {
	fd              int32
	events, revents int16
}

func pollInput(fd uintptr, ms int) (bool, error) {
	p := pollFD{fd: int32(fd), events: 1}
	ts := syscall.NsecToTimespec(int64(ms) * int64(time.Millisecond))
	_, _, errno := syscall.Syscall6(syscall.SYS_PPOLL, uintptr(unsafe.Pointer(&p)), 1, uintptr(unsafe.Pointer(&ts)), 0, 0, 0)
	if errno != 0 {
		return false, errno
	}
	if p.revents&1 != 0 {
		return true, nil
	}
	if p.revents != 0 {
		return false, io.EOF
	}
	return false, nil
}
func pick(v *view, in, out *os.File) (string, error) {
	fd := in.Fd()
	of := out.Fd()
	h, w, err := terminalSize(of)
	if err != nil {
		return "", errors.New("interactive tree requires terminal output (use list for a pipe)")
	}
	var prev syscall.Termios
	if err = ioctl(fd, syscall.TCGETS, unsafe.Pointer(&prev)); err != nil {
		return "", errors.New("interactive tree requires terminal input")
	}
	v.refresh()
	signals := make(chan os.Signal, 8)
	signal.Notify(signals, syscall.SIGWINCH, syscall.SIGINT, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGTSTP, syscall.SIGQUIT)
	defer signal.Stop(signals)
	raw := prev
	raw.Iflag &^= syscall.IGNBRK | syscall.BRKINT | syscall.PARMRK | syscall.ISTRIP | syscall.INLCR | syscall.IGNCR | syscall.ICRNL | syscall.IXON
	raw.Lflag &^= syscall.ECHO | syscall.ECHONL | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
	raw.Cflag &^= syscall.CSIZE | syscall.PARENB
	raw.Cflag |= syscall.CS8
	raw.Cc[syscall.VMIN] = 1
	raw.Cc[syscall.VTIME] = 0
	if err = ioctl(fd, syscall.TCSETS, unsafe.Pointer(&raw)); err != nil {
		return "", err
	}
	defer ioctl(fd, syscall.TCSETS, unsafe.Pointer(&prev))
	defer out.WriteString("\x1b[?2004l\x1b[?25h\x1b[?1049l")
	if _, err = out.WriteString("\x1b[?1049h\x1b[?25l\x1b[?2004h"); err != nil {
		return "", err
	}
	if v.initialize != nil {
		v.model.SetMode(nativepicker.Welcome)
	}
	var d nativepicker.Decoder
	dirty := true
	for {
		select {
		case sig := <-signals:
			if sig != syscall.SIGWINCH {
				return "", fmt.Errorf("picker interrupted: %s", sig)
			}
			h, w, err = terminalSize(of)
			if err != nil {
				return "", err
			}
			dirty = true
		default:
		}
		if dirty {
			frame, err := v.model.Render(h, w, v.color, v.notice)
			if err != nil {
				return "", err
			}
			if _, err = out.Write(frame); err != nil {
				return "", err
			}
			dirty = false
		}
		ms := 150
		if d.WaitingEscape() {
			ms = 65
		}
		ready, err := pollInput(fd, ms)
		if err == syscall.EINTR {
			continue
		}
		if err != nil {
			return "", err
		}
		c := nativepicker.Timeout
		if ready {
			var buf [1]byte
			n, err := syscall.Read(int(fd), buf[:])
			if err == syscall.EINTR {
				continue
			}
			if err != nil {
				return "", err
			}
			if n == 0 {
				return "", io.EOF
			}
			c = int(buf[0])
		}
		k, err := d.Push(c)
		if err != nil {
			return "", err
		}
		if k == 0 {
			continue
		}
		if h < 5 || w < 24 {
			if k == nativepicker.Interrupt || k == 'q' {
				return "", nil
			}
			continue
		}
		if id, done, err := v.key(k); done || err != nil {
			return id, err
		}
		dirty = true
	}
}
