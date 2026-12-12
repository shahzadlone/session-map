package sessionmap

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

// Bay deliberately opens its final pathname O_NOFOLLOW, so /proc/self/fd/N
// alone will not work. Give Bay a *private regular file* made from the pinned
// descriptor, never a second lookup of the operator-provided archive name.
// A reflink snapshots even in-place updates; otherwise the verifier and hash
// still consume exactly the same private copy. Never stage key or plaintext.
func (s store) verifyRecoveryBytes(key, archive string) (RecoveryReceipt, error) {
	var r RecoveryReceipt
	exe, err := bayPath()
	if err != nil {
		return r, errors.New("trusted Bay verifier unavailable")
	}
	f, err := os.OpenFile(archive, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return r, errors.New("cannot open selected archive as a regular file")
	}
	defer f.Close()
	info, err := f.Stat()
	const maxCipher = (256 << 30) + (512 << 20)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > maxCipher {
		return r, errors.New("selected archive is not a supported regular file")
	}
	if err = s.checkPrivate(true); err != nil {
		return r, err
	}
	dir, err := os.MkdirTemp(s.private, ".verify-")
	if err != nil {
		return r, err
	}
	defer os.RemoveAll(dir)
	name := filepath.Join(dir, "ciphertext")
	dst, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0400)
	if err != nil {
		return r, err
	}
	defer dst.Close()
	h := sha256.New()
	const ficlone = 0x40049409 // Linux _IOW(0x94, 9, int)
	_, _, cloneErr := syscall.Syscall(syscall.SYS_IOCTL, dst.Fd(), ficlone, f.Fd())
	if cloneErr == 0 {
		st, e := dst.Stat()
		if e != nil || st.Size() != info.Size() {
			return r, errors.New("archive size changed while snapshotting")
		}
		_, err = io.Copy(h, dst)
	} else {
		_, err = io.CopyN(io.MultiWriter(dst, h), f, info.Size())
		if err == nil {
			var extra [1]byte
			n, e := f.Read(extra[:])
			if n != 0 || e != io.EOF {
				err = errors.New("archive size changed while snapshotting")
			}
		}
	}
	if err != nil {
		return r, errors.New("could not snapshot the entire selected archive")
	}
	if err = dst.Close(); err != nil {
		return r, err
	}
	cmd := exec.Command(exe, "verify", "--key", key, name)
	var b cappedOutput
	cmd.Stdout = &b
	cmd.WaitDelay = 200 * time.Millisecond
	// Don't emit or wrap Bay stderr, argv, key contents or key path.
	if err = cmd.Run(); err != nil {
		return r, errors.New("Bay could not authenticate the archive with the selected key; nothing recorded")
	}
	dec := json.NewDecoder(bytes.NewReader(b.buf.Bytes()))
	dec.DisallowUnknownFields()
	var inv recoveryInventory
	if err = dec.Decode(&inv); err != nil || dec.Decode(&struct{}{}) != io.EOF || !inv.valid() {
		return r, errors.New("unrecognized Bay verification inventory; nothing recorded")
	}
	r.recoveryInventory = inv
	r.SHA256 = hex.EncodeToString(h.Sum(nil))
	r.VerifiedAt = recoveryNow()
	return r, nil
}

func (s store) recordVerification(t *tree, id, key, archive, label, backupAt string, all bool) (RecoveryReceipt, error) {
	var zero RecoveryReceipt
	if !all {
		if _, err := recoveryEntry(t, id); err != nil {
			return zero, err
		}
	}
	if key == "" || !recoveryLabel(label) {
		return zero, errors.New("explicit key file and printable source label (letters, digits, space, dot, dash or underscore; max 80) required")
	}
	if backupAt != "" {
		at, err := time.Parse(time.RFC3339Nano, backupAt)
		if err != nil || at.After(time.Now()) {
			return zero, errors.New("--backup-at requires a past operator-declared RFC3339 time")
		}
		backupAt = at.UTC().Format(time.RFC3339Nano)
	}
	r, err := s.verifyRecoveryBytes(key, archive)
	if err != nil {
		return zero, err
	}
	if backupAt != "" && r.Kind != "backup" {
		return zero, errors.New("--backup-at is only valid for full backups")
	}
	r.SourceLabel = label
	r.OperatorBackupAt = backupAt
	projects := make(map[string]bool, len(r.Projects))
	for _, p := range r.Projects {
		projects[p] = true
	}
	targets := make(map[string]string)
	for _, e := range t.Entries {
		if e.Kind == "bay" && (all || e.ID == id) && projects[e.Bay] {
			targets[e.ID] = e.Bay
		}
	}
	if len(targets) == 0 {
		return zero, errors.New("verified archive does not contain the selected map target(s); nothing recorded")
	}
	err = s.appendRecovery(targets, func(l *recoveryLedger) error {
		l.Verifications = append(l.Verifications, recoveryVerification{r, targets})
		return nil
	})
	return r, err
}
