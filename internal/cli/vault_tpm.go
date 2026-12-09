package cli

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"fmt"
	"os/exec"
	"strings"
)

// The TPM, through systemd-creds --user.

// vaultTPMReady says whether hi can seal to the TPM without root: a TPM,
// and systemd's full support for it. With partial support systemd seals
// with the host's key alone, so that is "no", with what to install.
var vaultTPMReady = func() (bool, string) {
	if _, err := exec.LookPath("systemd-creds"); err != nil {
		return false, "this machine has no systemd-creds"
	}
	if !vaultHasTPMChip() {
		return false, "this machine has no TPM"
	}
	out, err := exec.Command("systemd-analyze", "has-tpm2").CombinedOutput()
	if err == nil {
		return true, ""
	}
	if strings.Contains(string(out), "-libtss2-rc") || strings.Contains(string(out), "-libraries") {
		return false, "the TPM's library is missing; ask your IT team to run hi install tpm (it installs libtss2-rc0t64)"
	}
	return false, "systemd can't use the TPM (systemd-analyze has-tpm2)"
}

// vaultHasTPMChip says whether this machine has a TPM; tests replace it.
var vaultHasTPMChip = func() bool {
	return fileExists("/dev/tpmrm0") || fileExists("/sys/class/tpm/tpm0")
}

// vaultTPMSeal seals data for this user with the host's key and the TPM,
// bound to the chip only (no PCRs), so a firmware update doesn't lock the
// store but a copied disk can't open it.
var vaultTPMSeal = func(data []byte) ([]byte, error) {
	cmd := exec.Command("systemd-creds", "--user", "encrypt", "--with-key=host+tpm2", "--tpm2-pcrs=", "--name="+vaultCredName, "-", "-")
	cmd.Stdin = bytes.NewReader(data)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("systemd-creds encrypt: %s", qFirstLine(stderr.String(), err.Error()))
	}
	return out, nil
}

var vaultTPMOpen = func(sealed []byte) ([]byte, error) {
	cmd := exec.Command("systemd-creds", "--user", "decrypt", "--name="+vaultCredName, "-", "-")
	cmd.Stdin = bytes.NewReader(sealed)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("systemd-creds decrypt: %s", qFirstLine(stderr.String(), err.Error()))
	}
	return out, nil
}

// vaultSealedWithTPM is whether systemd really used the TPM: its
// credential's first 16 bytes name how it was sealed.
func vaultSealedWithTPM(sealed []byte) bool {
	raw := sealed
	if decoded, err := base64.StdEncoding.DecodeString(string(bytes.Join(bytes.Fields(sealed), nil))); err == nil {
		raw = decoded
	}
	if len(raw) < 16 {
		return false
	}
	for _, guid := range vaultTPMGUIDs {
		if bytes.Equal(raw[:16], guid) {
			return true
		}
	}
	return false
}
