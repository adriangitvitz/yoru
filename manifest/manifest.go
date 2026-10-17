package manifest

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"

	"github.com/adriangitvitz/yoru/lexer"
	"github.com/adriangitvitz/yoru/parser"
)

const SchemaVersion = "1"

type Construct struct {
	Kind         string   `json:"kind"`
	Name         string   `json:"name"`
	Effects      []string `json:"effects"`
	Capabilities []string `json:"capabilities,omitempty"`
	Ungoverned   string   `json:"ungoverned,omitempty"`
}

type Grant struct {
	Name      string   `json:"name"`
	Effects   []string `json:"effects"`
	AllowFlow []string `json:"allow_flow,omitempty"`
}

type Manifest struct {
	SchemaVersion string                       `json:"schema_version"`
	Constructs    []Construct                  `json:"constructs"`
	Capabilities  []Grant                      `json:"capabilities"`
	MCPPins       map[string]map[string]string `json:"mcp_pins,omitempty"`
	PublicKey     string                       `json:"public_key"`
	Signature     string                       `json:"signature"`
}

func FromProgram(prog *parser.Program) *Manifest {
	return FromPrograms([]*parser.Program{prog})
}

func FromSource(src string) (*Manifest, error) {
	p := parser.New(lexer.New(src))
	prog := p.ParseProgram()
	if errs := p.Errors(); len(errs) > 0 {
		return nil, fmt.Errorf("parse error: %s", errs[0])
	}
	return FromProgram(prog), nil
}

func (m *Manifest) canonicalBytes() ([]byte, error) {
	clone := *m
	clone.Signature = ""
	return json.Marshal(clone)
}

func (m *Manifest) Sign(priv ed25519.PrivateKey) error {
	m.PublicKey = hex.EncodeToString(priv.Public().(ed25519.PublicKey))
	m.Signature = ""
	body, err := m.canonicalBytes()
	if err != nil {
		return err
	}
	m.Signature = hex.EncodeToString(ed25519.Sign(priv, body))
	return nil
}

func (m *Manifest) Verify() bool {
	pub, err := hex.DecodeString(m.PublicKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return false
	}
	sig, err := hex.DecodeString(m.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return false
	}
	body, err := m.canonicalBytes()
	if err != nil {
		return false
	}
	return ed25519.Verify(ed25519.PublicKey(pub), body, sig)
}

func NewEphemeralKey() (ed25519.PrivateKey, error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	return priv, err
}

func KeyFromSeedHex(seedHex string) (ed25519.PrivateKey, error) {
	seed, err := hex.DecodeString(seedHex)
	if err != nil {
		return nil, fmt.Errorf("invalid signing key: not hex")
	}
	if len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("invalid signing key: need %d-byte seed, got %d", ed25519.SeedSize, len(seed))
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

func (m *Manifest) Marshal() ([]byte, error) {
	return json.MarshalIndent(m, "", "  ")
}

func Load(path string) (*Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("malformed manifest: %w", err)
	}
	return &m, nil
}

func LoadAndVerify(path, expectedPubKeyHex string) (*Manifest, error) {
	m, err := Load(path)
	if err != nil {
		return nil, err
	}
	if m.SchemaVersion != SchemaVersion {
		return nil, fmt.Errorf("unsupported manifest schema version %q (want %q)", m.SchemaVersion, SchemaVersion)
	}
	if expectedPubKeyHex != "" && m.PublicKey != expectedPubKeyHex {
		return nil, fmt.Errorf("manifest public key does not match the expected trust anchor")
	}
	if !m.Verify() {
		return nil, fmt.Errorf("manifest signature verification failed")
	}
	return m, nil
}

func sortedCopy(s []string) []string {
	if len(s) == 0 {
		return nil
	}
	out := make([]string, len(s))
	copy(out, s)
	sort.Strings(out)
	return out
}
