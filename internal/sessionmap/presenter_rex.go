package sessionmap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"time"
)

// A single Rex control connection spans verify and focus. Two CLI calls would
// let a restarted server at the same endpoint slip in between. Pass all data
// via --args; no map or user-provided text becomes Lua or shell source.
const rexPresenterScript = `
local a = rex.args
assert(rex.session_id == a.session and rex.block_id == a.block, "target changed")
local status = assert(rex.call("server.status"))
assert(status.instance_id and status.instance_id ~= "", "missing server identity")
assert(a.instance == "" or status.instance_id == a.instance, "server instance changed")
local target = {session_id=a.session, block_id=a.block}
local block = assert(rex.call("session.describe_block", target)).block
assert(block.block_id == a.block and block.placement == "placed", "block unavailable")
if a.focus then assert(rex.call("session.focus_block", target)) end
return {instance=status.instance_id}`

func (p *presenterPin) rexObserve(o *presenterObservation, focus bool) error {
	args, err := json.Marshal(struct {
		Session  string `json:"session"`
		Block    string `json:"block"`
		Instance string `json:"instance"`
		Focus    bool   `json:"focus"`
	}{p.Session, p.Target, p.Instance, focus})
	if err != nil {
		return err
	}
	endpoint := url.URL{Scheme: "unix", Path: p.Socket}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "rex", "--autostart=false", "--timeout", "3s", "-S", endpoint.String(), "do", "-s", p.Session, "-b", p.Target, "-e", rexPresenterScript, "--args", string(args))
	cmd.WaitDelay = time.Second
	data, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Don't print backend diagnostics: block labels/config are private
		// and could contain arbitrary terminal control characters.
		return fmt.Errorf("exact block unavailable or server identity unverified: %w", err)
	}
	var reply struct {
		Instance string `json:"instance"`
	}
	if err := json.Unmarshal(data, &reply); err != nil || !presenterUUID.MatchString(reply.Instance) || (p.Instance != "" && reply.Instance != p.Instance) {
		return errors.New("unverified Rex server identity")
	}
	p.Instance = reply.Instance
	o.Source = "rex.session.describe_block"
	return nil
}
