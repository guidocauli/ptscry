# Vendored code

- `crypto/`: golang.org/x/crypto v0.41.0, only the packages needed by `ssh` (BSD licence, see LICENSE).
- `sys/`: golang.org/x/sys v0.39.0, only `cpu`.

## Local change (ptscry)

`crypto/ssh/keys.go`: new package variable `SKRequiredFlags`. The Verify methods of
`sk-ecdsa-sha2-nistp256@openssh.com` and `sk-ssh-ed25519@openssh.com` refuse a signature whose
FIDO flags do not include all the bits in it. ptscry sets it to 0x05 (user present + user
verified, i.e. PIN/biometric: OpenSSH `verify-required`). Everything else is unmodified.

## vt (github.com/charmbracelet/x/vt v0.1.0)

`vt/`: the terminal emulator of ptscry-tui and ptscry-gui (MIT licence, see vt/LICENSE), used through
`replace` in `tui/go.mod` and `gui/go.mod`. Local changes, only in `scrollback.go`:

- the scrollback keeps its lines in `buf[start:]`: dropping the oldest line advances `start`, and the
  dead head is reclaimed in one copy once it is as long as the live part (amortized O(1)). Upstream
  removed the first line with `slices.Delete`, moving every line of the buffer at every new line
  once the buffer was full: with 5 000-10 000 lines a few MB of output took seconds, with the
  "unlimited" scrollback of the GUI (1 000 000 lines) the window stalled.
- `Push` recognises an empty cell without style and link (`blankCell`) without `Cell.Equal`, which
  compares the colours through `RGBA()` and was half of the time of `Push`.

Measured on 2.3 MB of output (`seq 1 300000`): 3.5 s before, 0.69 s after.
