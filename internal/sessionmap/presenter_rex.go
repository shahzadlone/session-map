package sessionmap

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os/exec"
	"time"

	"github.com/shahzadlone/session-map/internal/nativepresenter"
)

// The script holds one connection across observation and focus. A permit
// echoes the exact evidence checked by Vive, so stray CLI output cannot
// substitute an observation. EOF is never a permit. IDs are data, not Lua.
const rexPresenterScript = `
local target = {session_id=rex.args.session, block_id=rex.args.block}
local status = assert(rex.call("server.status"))
local block = assert(rex.call("session.describe_block", target)).block
local evidence = rex.json.encode({session=rex.session_id, selected=rex.block_id,
  instance=status.instance_id, described=block.block_id, placement=block.placement})
io.write(evidence, "\n")
io.flush()
local permit = io.read("*l")
if permit == "focus " .. evidence then
  assert(rex.call("session.focus_block", target))
else
  assert(permit == "inspect " .. evidence)
end`

func (p *presenterPin) rexObserve(focus bool) error {
	args, err := json.Marshal(struct {
		Session string `json:"session"`
		Block   string `json:"block"`
	}{p.Session, p.Target})
	if err != nil {
		return err
	}
	endpoint := url.URL{Scheme: "unix", Path: p.Socket}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "rex", "--autostart=false", "--timeout", "3s", "-S", endpoint.String(), "do", "-s", p.Session, "-b", p.Target, "-e", rexPresenterScript, "--args", string(args))
	cmd.WaitDelay = time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	defer out.Close()
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("exact block unavailable or server identity unverified: %w", err)
	}

	// A descendant that inherited stdout must not keep the observation read
	// blocked after CommandContext terminates the client.
	stopClose := context.AfterFunc(ctx, func() { out.Close(); in.Close() })
	defer stopClose()

	// Valid evidence is a few hundred ASCII bytes: full fixed-width IDs and
	// the literal placement. Reject oversize or unterminated lines, without
	// collecting arbitrary client output or printing private diagnostics.
	line, readErr := bufio.NewReader(out).ReadSlice('\n')
	var reply struct{ Session, Selected, Instance, Described, Placement string }
	permit := ""
	if readErr == nil && json.Unmarshal(line, &reply) == nil {
		switch nativepresenter.RexPermit(p.Session, p.Target, p.Instance, reply.Session, reply.Selected, reply.Instance, reply.Described, reply.Placement, focus) {
		case nativepresenter.RexInspect:
			permit = "inspect "
		case nativepresenter.RexFocus:
			permit = "focus "
		}
	}
	if permit != "" {
		if _, err = io.WriteString(in, permit); err == nil {
			_, err = in.Write(line)
		}
	}
	// Release both pipes on refusal as well; Rex must exit before we report
	// a successful inspection, record an instance, or acknowledge focus.
	in.Close()
	out.Close()
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if waitErr != nil {
		return fmt.Errorf("exact block unavailable or server identity unverified: %w", waitErr)
	}
	if permit == "" || err != nil {
		return errors.New("exact block unavailable or server identity unverified")
	}
	p.Instance = reply.Instance
	return nil
}
