package sessionmap

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/shahzadlone/session-map/internal/nativepresenter"
)

// Herdr's wN:pN IDs are stable within a server, not across servers. Identify
// the connected Linux peer, not the socket pathname (it can be rebound). A
// relay/forward is not the server; its lifetime cannot vouch for a pane ID.
func herdrInstance(conn *net.UnixConn) (string, error) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return "", err
	}
	var cred *syscall.Ucred
	var sockErr error
	err = raw.Control(func(fd uintptr) {
		cred, sockErr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	})
	if err != nil {
		return "", err
	}
	if sockErr != nil || cred.Pid <= 0 || cred.Uid != uint32(os.Geteuid()) {
		return "", errors.New("cannot verify a local same-user Herdr peer")
	}
	bin, err := exec.LookPath("herdr")
	if err != nil {
		return "", err
	}
	trusted, err := os.Stat(bin)
	if err != nil {
		return "", err
	}
	proc := "/proc/" + strconv.Itoa(int(cred.Pid))
	peer, err := os.Stat(proc + "/exe")
	if err != nil || !os.SameFile(trusted, peer) {
		return "", errors.New("socket peer is not the installed Herdr executable; refusing forwarded or unverifiable socket")
	}
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return "", err
	}
	bootID := strings.TrimSpace(string(boot))
	stat, err := os.ReadFile(proc + "/stat")
	if err != nil {
		return "", err
	}
	start, ok := nativepresenter.StartTime(bootID, stat)
	if !ok {
		return "", errors.New("cannot verify Herdr server process lifetime")
	}
	return fmt.Sprintf("%s:%d:%d", bootID, cred.Pid, start), nil
}

type herdrPane struct {
	PaneID     string `json:"pane_id"`
	TerminalID string `json:"terminal_id"`
	Activity   string `json:"agent_status"`
	Focused    *bool  `json:"focused"`
}

// Herdr serves one NDJSON request per connection. Check the peer again on the
// actual focus connection before sending anything, not just on the get call.
func (p *presenterPin) herdrCall(method string) (herdrPane, error) {
	var pane herdrPane
	conn, err := net.DialTimeout("unix", p.Socket, 2*time.Second)
	if err != nil {
		return pane, err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		return pane, err
	}
	instance, err := herdrInstance(conn.(*net.UnixConn))
	if err != nil {
		return pane, err
	}
	if !nativepresenter.SamePeer(p.Instance, instance) {
		return pane, errors.New("server instance changed; pin the intended pane again")
	}
	if _, err = fmt.Fprintf(conn, "{\"id\":\"sm\",\"method\":%q,\"params\":{\"pane_id\":%q}}\n", method, p.Target); err != nil {
		return pane, err
	}
	var reply struct {
		ID     string `json:"id"`
		Result struct {
			Type string    `json:"type"`
			Pane herdrPane `json:"pane"`
		} `json:"result"`
		Error json.RawMessage `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(conn, maxBytes)).Decode(&reply); err != nil {
		return pane, err
	}
	pane = reply.Result.Pane
	switch nativepresenter.PaneReply(reply.ID, reply.Result.Type, p.Target, pane.PaneID, p.Terminal, pane.TerminalID, reply.Error != nil, cleanName(pane.TerminalID)) {
	case nativepresenter.PaneVerified:
	case nativepresenter.PaneTerminalChanged:
		return pane, errors.New("terminal identity changed; pin the intended pane again")
	default:
		return pane, errors.New("exact pane not found or unverified response")
	}
	p.Instance, p.Terminal = instance, pane.TerminalID
	return pane, nil
}

func (p *presenterPin) herdrObserve(o *presenterObservation, focus bool) error {
	method := "pane.get"
	if focus {
		method = "pane.focus"
	}
	pane, err := p.herdrCall(method)
	if err != nil {
		return err
	}
	activity, ok := nativepresenter.Activity(pane.Activity, focus, pane.Focused != nil && *pane.Focused)
	if !ok {
		return errors.New("Herdr did not confirm focus")
	}
	o.Focused, o.Activity = pane.Focused, activity
	return nil
}
