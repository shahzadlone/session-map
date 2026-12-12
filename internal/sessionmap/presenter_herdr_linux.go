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
	// proc(5): field 2 is a parenthesized name which can itself contain ')'.
	line := string(stat)
	end := strings.LastIndexByte(line, ')')
	fields := strings.Fields(line[end+1:])
	if !presenterUUID.MatchString(bootID) || end < 0 || len(fields) <= 19 {
		return "", errors.New("cannot verify Herdr server process lifetime")
	}
	start, err := strconv.ParseUint(fields[19], 10, 64) // field 22: starttime
	if err != nil {
		return "", err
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
	if p.Instance != "" && p.Instance != instance {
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
	if reply.ID != "sm" || reply.Error != nil || reply.Result.Type != "pane_info" || pane.PaneID != p.Target || !cleanName(pane.TerminalID) {
		return pane, errors.New("exact pane not found or unverified response")
	}
	if p.Terminal != "" && p.Terminal != pane.TerminalID {
		return pane, errors.New("terminal identity changed; pin the intended pane again")
	}
	p.Instance, p.Terminal = instance, pane.TerminalID
	return pane, nil
}

func (p *presenterPin) herdrObserve(o *presenterObservation, focus bool) error {
	pane, err := p.herdrCall("pane.get")
	if err != nil {
		return err
	}
	if focus {
		pane, err = p.herdrCall("pane.focus")
		if err != nil {
			return err
		}
		if pane.Focused == nil || !*pane.Focused {
			return errors.New("Herdr did not confirm focus")
		}
	}
	o.Source, o.Focused = "herdr.pane", pane.Focused
	switch pane.Activity {
	case "idle", "working", "blocked", "done":
		o.Activity = pane.Activity
	}
	return nil
}
