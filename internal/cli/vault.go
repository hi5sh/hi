package cli

// The server's vault (docs/specs/approved/hi_server_vault.md): one store
// for every secret hi keeps, encrypted on disk. A random data key
// encrypts each version of each path with XChaCha20-Poly1305; the data
// key is kept once per slot (the machine's TPM, a key file, the recovery
// key), as LUKS does, and any one slot opens the store.
//
// The server holds the data key (vault_server.go): the apps' services,
// the page, and commands ask it on its socket to open or seal a version,
// and it logs each read. Only where no server runs does a process open
// the store itself, with a slot that opens by itself (tpm, file); a
// passphrase only a person types, so only the server holds what it opens.

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	vaultSlotTPM        = "tpm"
	vaultSlotFile       = "file"
	vaultSlotPassphrase = "passphrase"
	vaultSlotRecovery   = "recovery"

	// vaultPassphraseLeast is a passphrase's least length.
	vaultPassphraseLeast = 12

	// vaultRecoveryPath holds the recovery key's words until the owner
	// saves them; then hi forgets them.
	vaultRecoveryPath  = "hi/vault/recovery"
	vaultRecoveryName  = "words"
	vaultRecoveryWords = 24

	// vaultCredName binds the TPM's sealed copy to its use.
	vaultCredName = "hi-vault"
)

// vaultTPMGUIDs are systemd's IDs, the credential's first 16 bytes, for
// a credential sealed with the host's key and the TPM for one user
// (systemd 256 and newer). Anything else, such as the host's key alone
// (55b9ed1d-3859-4d43-a831-9d2ebb332ac6) that systemd falls back to
// without a word, is not a tpm slot.
var vaultTPMGUIDs = [][]byte{
	{0xef, 0x4a, 0xc1, 0x36, 0x79, 0xa9, 0x48, 0x0e, 0xa7, 0xdb, 0x68, 0x89, 0x7f, 0x9f, 0x16, 0x5d},
}

// vaultWordsText is BIP-0039's English word list (bitcoin/bips,
// bip-0039/english.txt, sha256 2f5eed53…dbda; MIT licensed): 2048 words,
// so each is 11 bits of the recovery key.
//
//go:embed vault_words.txt
var vaultWordsText string

var vaultWords = strings.Fields(vaultWordsText)

// vaultDir is the store: keys.json (the slots) and paths/, one file per
// path. It sits in hi's state, beside the server's own.
func vaultDir() string {
	if vaultTestDir != nil {
		return vaultTestDir()
	}
	if dir := os.Getenv("HI_VAULT_DIR"); dir != "" {
		return dir
	}
	parent, err := orgStateParent()
	if err != nil {
		return ""
	}
	return filepath.Join(parent, "vault")
}

// vaultKeyDir holds the file slot's key, in a folder of its own outside
// hi's state, so no backup of the state or snapshot takes it.
func vaultKeyDir() string {
	if vaultTestDir != nil {
		return vaultTestDir() + "-key"
	}
	if dir := os.Getenv("HI_VAULT_KEY_DIR"); dir != "" {
		return dir
	}
	return filepath.Join(hiConfigDirectory(), "vault-key")
}

func vaultKeyFile() string { return filepath.Join(vaultKeyDir(), "key") }

func vaultKeysPath() string { return filepath.Join(vaultDir(), "keys.json") }

// vaultExists is whether this machine has a store. Until it does, every
// secret is the file it was.
func vaultExists() bool {
	dir := vaultDir()
	if dir == "" {
		return false
	}
	if vaultTestDir != nil && !fileExists(filepath.Join(dir, "keys.json")) {
		// A test's leftover goroutine may race the next test's folder.
		initVault(vaultSlotFile)
	}
	return fileExists(filepath.Join(dir, "keys.json"))
}

// vaultTestDir is set by tests that run with a vault in every test's own
// state (HI_TEST_VAULT=1), made the first time it's asked for.
var vaultTestDir func() string

// vaultKeys is keys.json: the data key, once per slot.
type vaultKeys struct {
	Version int         `json:"version"`
	Created time.Time   `json:"created"`
	Slots   []vaultSlot `json:"slots"`
	// RecoveryPublic is the X25519 public half derived from the recovery
	// key, which hi seals snapshot keys to without knowing the words;
	// RecoveryBoxSalt is its derivation's salt.
	RecoveryPublic  []byte `json:"recovery_public,omitempty"`
	RecoveryBoxSalt []byte `json:"recovery_box_salt,omitempty"`
	// Check is the data key's hash under a fixed label, so an unwrapped
	// key is known to be the right one.
	Check []byte `json:"check"`
}

type vaultSlot struct {
	Kind    string    `json:"kind"`
	Created time.Time `json:"created"`
	Machine string    `json:"machine,omitempty"`
	// Wrapped is the data key: sealed by systemd for tpm, encrypted with
	// the key file's or the recovery key's key otherwise.
	Wrapped []byte `json:"wrapped"`
	Salt    []byte `json:"salt,omitempty"`
}

func (k vaultKeys) slot(kind string) (vaultSlot, bool) {
	for _, slot := range k.Slots {
		if slot.Kind == kind {
			return slot, true
		}
	}
	return vaultSlot{}, false
}

func (k *vaultKeys) setSlot(slot vaultSlot) {
	k.Slots = slices.DeleteFunc(k.Slots, func(s vaultSlot) bool { return s.Kind == slot.Kind })
	k.Slots = append(k.Slots, slot)
	order := map[string]int{vaultSlotTPM: 0, vaultSlotFile: 1, vaultSlotPassphrase: 2, vaultSlotRecovery: 3}
	sort.SliceStable(k.Slots, func(i, j int) bool { return order[k.Slots[i].Kind] < order[k.Slots[j].Kind] })
}

func (k vaultKeys) kinds() []string {
	var kinds []string
	for _, slot := range k.Slots {
		kinds = append(kinds, slot.Kind)
	}
	return kinds
}

func loadVaultKeys() (vaultKeys, error) {
	var keys vaultKeys
	data, err := os.ReadFile(vaultKeysPath())
	if err != nil {
		return keys, err
	}
	if err := json.Unmarshal(data, &keys); err != nil {
		return keys, fmt.Errorf("the vault's keys.json: %w", err)
	}
	return keys, nil
}

func saveVaultKeys(keys vaultKeys) error {
	return writeJSONFile(vaultKeysPath(), keys, 0o600)
}

func vaultKeyCheck(key []byte) []byte {
	sum := sha256.Sum256(append([]byte("hi-vault-check\x00"), key...))
	return sum[:]
}

// ---------------------------------------------------------------------------
// the store

// vaultStore is an open store: the data key, in this process's memory,
// or, remote, the server's, which opens and seals each version for this
// process (vault_server.go).
type vaultStore struct {
	dir    string
	key    []byte
	remote bool
}

// openVersion decrypts one version's sealed bytes.
func (v *vaultStore) openVersion(path string, version int, sealed []byte) ([]byte, error) {
	if v.remote {
		return vaultRemoteOpen(path, version, sealed)
	}
	return vaultOpenSealed(v.key, sealed, vaultVersionAD(path, version))
}

// sealVersion encrypts one version's values.
func (v *vaultStore) sealVersion(path string, version int, plain []byte) ([]byte, error) {
	if v.remote {
		return vaultRemoteSeal(path, version, plain)
	}
	return vaultSeal(v.key, plain, vaultVersionAD(path, version))
}

// vaultLockedError is a store no slot opened.
type vaultLockedError struct{ why string }

func (e vaultLockedError) Error() string {
	return "the server's vault is locked (" + e.why + "); an admin unlocks it on the admin page or with hi server vault unlock"
}

var (
	vaultMu     sync.Mutex
	vaultOpened = map[string]*vaultStore{}
)

// openVault is this machine's store, once per process: the key the
// server holds, asked for on its socket; in the server, its own; where no
// server runs, opened here with the first slot that opens by itself.
func openVault() (*vaultStore, error) {
	dir := vaultDir()
	vaultMu.Lock()
	defer vaultMu.Unlock()
	if store := vaultOpened[dir]; store != nil {
		return store, nil
	}
	if vaultServing != nil {
		// The server: the key it holds, never cached, so a lock holds.
		if key := vaultServing.key(); key != nil {
			return &vaultStore{dir: dir, key: key}, nil
		}
		return nil, vaultLockedError{vaultServing.lockedWhy()}
	}
	if status, reached := vaultAskServer(); reached {
		if !status.Open {
			return nil, vaultLockedError{status.Why}
		}
		store := &vaultStore{dir: dir, remote: true}
		vaultOpened[dir] = store
		return store, nil
	}
	key, err := vaultOpenBySlots()
	if err != nil {
		return nil, err
	}
	store := &vaultStore{dir: dir, key: key}
	vaultOpened[dir] = store
	return store, nil
}

// vaultOpenBySlots unwraps the data key with the first slot that opens
// by itself: the TPM, or the key file.
func vaultOpenBySlots() ([]byte, error) {
	key, _, err := vaultOpenSlot()
	return key, err
}

// vaultOpenSlot is vaultOpenBySlots, and the slot that opened it.
func vaultOpenSlot() ([]byte, string, error) {
	keys, err := loadVaultKeys()
	if err != nil {
		return nil, "", err
	}
	var why []string
	for _, slot := range keys.Slots {
		var key []byte
		switch slot.Kind {
		case vaultSlotTPM:
			key, err = vaultTPMOpen(slot.Wrapped)
		case vaultSlotFile:
			var fileKey []byte
			if fileKey, err = readVaultKeyFile(); err == nil {
				key, err = vaultOpenSealed(fileKey, slot.Wrapped, vaultSlotAD(slot.Kind))
			}
		default:
			continue
		}
		if err == nil && !bytes.Equal(vaultKeyCheck(key), keys.Check) {
			err = errors.New("it gave the wrong key")
		}
		if err != nil {
			why = append(why, slot.Kind+": "+err.Error())
			continue
		}
		return key, slot.Kind, nil
	}
	if len(why) == 0 {
		why = append(why, "no slot opens it by itself")
	}
	return nil, "", vaultLockedError{strings.Join(why, "; ")}
}

// vaultUnwrap opens the data key with what a person typed: the recovery
// key's words, or a passphrase. kind says which it was.
func vaultUnwrap(keys vaultKeys, secret string) (key []byte, kind string, err error) {
	if entropy, err := vaultRecoveryDecode(secret); err == nil {
		slot, ok := keys.slot(vaultSlotRecovery)
		if !ok {
			return nil, "", errors.New("the vault has no recovery slot")
		}
		key, err := vaultOpenSealed(vaultStretch(entropy, slot.Salt), slot.Wrapped, vaultSlotAD(vaultSlotRecovery))
		if err != nil || !bytes.Equal(vaultKeyCheck(key), keys.Check) {
			return nil, vaultSlotRecovery, errors.New("that isn't this vault's recovery key")
		}
		return key, vaultSlotRecovery, nil
	} else if len(vaultRecoveryFields(secret)) == vaultRecoveryWords {
		return nil, vaultSlotRecovery, err
	}
	slot, ok := keys.slot(vaultSlotPassphrase)
	if !ok {
		return nil, "", errors.New("the vault has no passphrase; unlock it with the recovery key's 24 words")
	}
	key, err = vaultOpenSealed(vaultStretch([]byte(secret), slot.Salt), slot.Wrapped, vaultSlotAD(vaultSlotPassphrase))
	if err != nil || !bytes.Equal(vaultKeyCheck(key), keys.Check) {
		return nil, vaultSlotPassphrase, errors.New("that isn't the vault's passphrase")
	}
	return key, vaultSlotPassphrase, nil
}

// vaultResealHere replaces the tpm and file slots when none of them opens
// on this machine (a moved or restored server, a lost key file) with a
// new tpm slot, else a file slot, so the store opens by itself again. A
// store that had neither, a passphrase's alone, stays so. It says what it
// did, or "".
func vaultResealHere(keys *vaultKeys, dataKey []byte) (string, error) {
	had := slices.ContainsFunc(keys.Slots, func(s vaultSlot) bool { return s.Kind == vaultSlotTPM || s.Kind == vaultSlotFile })
	if !had {
		return "", nil
	}
	if key, err := vaultOpenBySlots(); err == nil && bytes.Equal(key, dataKey) {
		return "", nil
	}
	kind, why := vaultSlotTPM, ""
	next, err := vaultWrapSlot(vaultSlotTPM, dataKey, nil)
	if err != nil {
		why = err.Error()
		kind = vaultSlotFile
		if next, err = vaultWrapSlot(vaultSlotFile, dataKey, nil); err != nil {
			return "", err
		}
	}
	keys.Slots = slices.DeleteFunc(keys.Slots, func(s vaultSlot) bool { return s.Kind == vaultSlotTPM || s.Kind == vaultSlotFile })
	keys.setSlot(next)
	if why != "" {
		return kind + " (no tpm: " + why + ")", nil
	}
	return kind, nil
}

// vaultForget drops this process's open stores, for tests and lock.
func vaultForget() {
	vaultMu.Lock()
	defer vaultMu.Unlock()
	vaultOpened = map[string]*vaultStore{}
}

func readVaultKeyFile() ([]byte, error) {
	data, err := os.ReadFile(vaultKeyFile())
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("its key file %s is gone", vaultKeyFile())
		}
		return nil, err
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("its key file %s isn't a key", vaultKeyFile())
	}
	return key, nil
}

// vaultWrapSlot keeps the data key in a new slot of kind; secret is the
// recovery key's entropy or the passphrase.
func vaultWrapSlot(kind string, dataKey []byte, secret []byte) (vaultSlot, error) {
	host, _ := os.Hostname()
	slot := vaultSlot{Kind: kind, Created: computeNow().UTC(), Machine: host}
	switch kind {
	case vaultSlotTPM:
		if ok, why := vaultTPMReady(); !ok {
			return slot, errors.New(why)
		}
		sealed, err := vaultTPMSeal(dataKey)
		if err != nil {
			return slot, err
		}
		if !vaultSealedWithTPM(sealed) {
			return slot, errors.New("systemd sealed it without the TPM; ask your IT team to install libtss2-rc0t64 (sudo apt install libtss2-rc0t64)")
		}
		opened, err := vaultTPMOpen(sealed)
		if err != nil || !bytes.Equal(opened, dataKey) {
			return slot, fmt.Errorf("the TPM's copy didn't open again: %v", err)
		}
		slot.Wrapped = sealed
	case vaultSlotFile:
		fileKey, err := readVaultKeyFile()
		if err != nil {
			fileKey = vaultRandom(32)
			if err := os.MkdirAll(vaultKeyDir(), 0o700); err != nil {
				return slot, err
			}
			// In one step: a crash never leaves the place with no key.
			if err := writeFileDurable(vaultKeyFile(), []byte(base64.StdEncoding.EncodeToString(fileKey)+"\n"), 0o400); err != nil {
				return slot, err
			}
		}
		if slot.Wrapped, err = vaultSeal(fileKey, dataKey, vaultSlotAD(kind)); err != nil {
			return slot, err
		}
	case vaultSlotRecovery, vaultSlotPassphrase:
		if kind == vaultSlotPassphrase && len([]rune(string(secret))) < vaultPassphraseLeast {
			return slot, fmt.Errorf("a passphrase has at least %d characters; a few words are easiest to type", vaultPassphraseLeast)
		}
		slot.Salt = vaultRandom(16)
		wrapped, err := vaultSeal(vaultStretch(secret, slot.Salt), dataKey, vaultSlotAD(kind))
		if err != nil {
			return slot, err
		}
		slot.Wrapped = wrapped
	default:
		return slot, fmt.Errorf("no slot called %q: tpm, file, passphrase, or recovery", kind)
	}
	return slot, nil
}

// vaultLock takes the store's lock for a change, across processes.
func vaultLock() (func(), error) {
	if err := os.MkdirAll(vaultDir(), 0o700); err != nil {
		return nil, err
	}
	return lockFile(filepath.Join(vaultDir(), ".lock"))
}

// vaultInitResult is what creating the store did.
type vaultInitResult struct {
	Slot string // tpm or file
	Why  string // why not tpm, when file
}

// initVault creates the store: the data key, the slot that opens by
// itself (tpm where hi can use it, else file, or the one asked for) or a
// passphrase, and the recovery key, which waits in the store for the
// owner.
func initVault(want string, passphrase ...string) (vaultInitResult, error) {
	var result vaultInitResult
	unlock, err := vaultLock()
	if err != nil {
		return result, err
	}
	defer unlock()
	if fileExists(vaultKeysPath()) {
		return result, errors.New("this machine has a vault already (hi server vault)")
	}
	dataKey := vaultRandom(32)
	keys := vaultKeys{Version: 1, Created: computeNow().UTC(), Check: vaultKeyCheck(dataKey)}
	switch want {
	case "", vaultSlotTPM:
		slot, err := vaultWrapSlot(vaultSlotTPM, dataKey, nil)
		if err == nil {
			keys.setSlot(slot)
			result.Slot = vaultSlotTPM
			break
		}
		if want == vaultSlotTPM {
			return result, err
		}
		result.Why = err.Error()
		fallthrough
	case vaultSlotFile:
		slot, err := vaultWrapSlot(vaultSlotFile, dataKey, nil)
		if err != nil {
			return result, err
		}
		keys.setSlot(slot)
		result.Slot = vaultSlotFile
	case vaultSlotPassphrase:
		if len(passphrase) == 0 {
			return result, errors.New("a passphrase vault needs its passphrase")
		}
		slot, err := vaultWrapSlot(vaultSlotPassphrase, dataKey, []byte(passphrase[0]))
		if err != nil {
			return result, err
		}
		keys.setSlot(slot)
		result.Slot = vaultSlotPassphrase
	default:
		return result, fmt.Errorf("a vault opens with tpm, file, or passphrase; %q isn't one", want)
	}
	words, err := vaultNewRecovery(&keys, dataKey)
	if err != nil {
		return result, err
	}
	if err := os.MkdirAll(filepath.Join(vaultDir(), "paths"), 0o700); err != nil {
		return result, err
	}
	store := &vaultStore{dir: vaultDir(), key: dataKey}
	if err := store.putLocked(vaultRecoveryPath, vaultData{Values: map[string]string{vaultRecoveryName: words}}, "hi"); err != nil {
		return result, err
	}
	if err := saveVaultKeys(keys); err != nil {
		return result, err
	}
	if vaultServing != nil {
		vaultServing.opened(dataKey, "init")
	} else if !vaultServerRuns() {
		vaultMu.Lock()
		vaultOpened[store.dir] = store
		vaultMu.Unlock()
	}
	vaultAudit("hi", "vault.init", "vault", "opens with "+strings.Join(keys.kinds(), ", "))
	return result, nil
}

// vaultNewRecovery makes a recovery key, puts its slot and public half in
// keys, and returns its words.
func vaultNewRecovery(keys *vaultKeys, dataKey []byte) (string, error) {
	entropy := vaultRandom(32)
	slot, err := vaultWrapSlot(vaultSlotRecovery, dataKey, entropy)
	if err != nil {
		return "", err
	}
	keys.setSlot(slot)
	keys.RecoveryBoxSalt = vaultRandom(16)
	_, public, err := vaultRecoveryBox(entropy, keys.RecoveryBoxSalt)
	if err != nil {
		return "", err
	}
	keys.RecoveryPublic = public
	return vaultRecoveryEncode(entropy), nil
}

// vaultUnlockHere opens the store, where no server runs, with the
// recovery key (a moved machine, a lost key file), and keeps it open: a
// new tpm slot in place of the old, else a file slot. A passphrase opens
// nothing here: only the server can hold what it opens.
func vaultUnlockHere(words string) (string, error) {
	unlock, err := vaultLock()
	if err != nil {
		return "", err
	}
	defer unlock()
	keys, err := loadVaultKeys()
	if err != nil {
		return "", err
	}
	dataKey, kind, err := vaultUnwrap(keys, words)
	if err != nil {
		vaultAudit(vaultActor(), "vault.unlock", "vault", "refused: "+err.Error())
		return "", err
	}
	if kind != vaultSlotRecovery {
		return "", errors.New("the server holds what a passphrase opens, and it isn't running: start it (systemctl --user start hi-server.service), then unlock")
	}
	resealed, err := vaultResealHere(&keys, dataKey)
	if err != nil {
		return "", err
	}
	if resealed == "" {
		next, err := vaultWrapSlot(vaultSlotTPM, dataKey, nil)
		resealed = vaultSlotTPM
		if err != nil {
			if next, err = vaultWrapSlot(vaultSlotFile, dataKey, nil); err != nil {
				return "", err
			}
			resealed = vaultSlotFile
		}
		keys.setSlot(next)
	}
	if err := saveVaultKeys(keys); err != nil {
		return "", err
	}
	vaultMu.Lock()
	vaultOpened[vaultDir()] = &vaultStore{dir: vaultDir(), key: dataKey}
	vaultMu.Unlock()
	vaultAudit(vaultActor(), "vault.unlock", "vault", "with the recovery key; now opens with "+resealed)
	return resealed, nil
}
