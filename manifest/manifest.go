// Package manifest builds, signs, and verifies the governance manifest: the
// durable, tamper-evident record of every governed construct's declared
// effect set and permission-capability set (governance Item 3).
//
// The manifest records the DECLARED sets (the contract the typechecker
// verified in Items 1-2), not the runtime-observed sets — the declared set
// is the authority the runtime binds against in Item 5. It is built from a
// type-checked program's AST, canonicalized (deterministic ordering),
// stamped with a schema version, and signed with Ed25519 so a post-hoc edit
// is detectable.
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

// SchemaVersion is stamped into every manifest. The runtime refuses a
// manifest whose version it does not support (Item 5). Bump on any
// breaking change to the Construct/Grant shape.
const SchemaVersion = "1"

// Construct is one governed declaration's recorded authority.
type Construct struct {
	Kind         string   `json:"kind"` // "tool" | "agent" | "pipeline" | "service"
	Name         string   `json:"name"`
	Effects      []string `json:"effects"`
	Capabilities []string `json:"capabilities,omitempty"`
}

// Grant is a permission-capability declaration: the effects it authorizes.
type Grant struct {
	Name      string   `json:"name"`
	Effects   []string `json:"effects"`
	AllowFlow []string `json:"allow_flow,omitempty"`
}

// Manifest is the signed, versioned governance artifact.
type Manifest struct {
	SchemaVersion string      `json:"schema_version"`
	Constructs    []Construct `json:"constructs"`
	Capabilities  []Grant     `json:"capabilities"`
	PublicKey     string      `json:"public_key"` // hex-encoded Ed25519 public key
	Signature     string      `json:"signature"`  // hex-encoded Ed25519 signature over the canonical bytes
}

// FromProgram builds an unsigned manifest from a (type-checked) program.
// Callers MUST type-check first; the manifest records declarations verbatim
// and does not itself validate them.
func FromProgram(prog *parser.Program) *Manifest {
	m := &Manifest{SchemaVersion: SchemaVersion}
	for _, stmt := range prog.Statements {
		switch s := stmt.(type) {
		case *parser.ToolDecl:
			m.Constructs = append(m.Constructs, Construct{
				Kind: "tool", Name: s.Name,
				Effects: sortedCopy(s.Effects), Capabilities: sortedCopy(s.Capabilities),
			})
		case *parser.AgentDecl:
			m.Constructs = append(m.Constructs, Construct{
				Kind: "agent", Name: s.Name,
				Effects: sortedCopy(s.Effects), Capabilities: sortedCopy(s.Capabilities),
			})
		case *parser.PipelineDecl:
			m.Constructs = append(m.Constructs, Construct{
				Kind: "pipeline", Name: s.Name, Effects: sortedCopy(s.Effects),
			})
		case *parser.ServiceDecl:
			m.Constructs = append(m.Constructs, Construct{
				Kind: "service", Name: s.Name, Effects: sortedCopy(s.Effects),
			})
		case *parser.CapabilityDecl:
			m.Capabilities = append(m.Capabilities, Grant{
				Name: s.Name, Effects: sortedCopy(s.Effects), AllowFlow: sortedCopy(s.AllowFlow),
			})
		}
	}
	// Deterministic ordering so the canonical bytes (and signature) are
	// stable across builds of the same source.
	sort.Slice(m.Constructs, func(i, j int) bool {
		if m.Constructs[i].Kind != m.Constructs[j].Kind {
			return m.Constructs[i].Kind < m.Constructs[j].Kind
		}
		return m.Constructs[i].Name < m.Constructs[j].Name
	})
	sort.Slice(m.Capabilities, func(i, j int) bool {
		return m.Capabilities[i].Name < m.Capabilities[j].Name
	})
	return m
}

// FromSource lexes, parses, and builds a manifest. It does NOT type-check —
// callers that need validation run the typechecker separately.
func FromSource(src string) (*Manifest, error) {
	p := parser.New(lexer.New(src))
	prog := p.ParseProgram()
	if errs := p.Errors(); len(errs) > 0 {
		return nil, fmt.Errorf("parse error: %s", errs[0])
	}
	return FromProgram(prog), nil
}

// canonicalBytes returns the deterministic byte encoding used for signing
// and verification: the manifest with an empty Signature field.
func (m *Manifest) canonicalBytes() ([]byte, error) {
	clone := *m
	clone.Signature = ""
	return json.Marshal(clone)
}

// Sign stamps the manifest with the public key and an Ed25519 signature over
// its canonical bytes. When seed is nil an ephemeral key is generated (the
// build's public key becomes the trust anchor for that build); otherwise the
// caller-provided key is used (deployer-managed authenticity).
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

// Verify reports whether the signature is valid for the embedded public key.
// It proves integrity (the manifest was not edited after signing); authenticity
// against a maliciously regenerated key is the runtime's job in Item 5, which
// checks the public key against a binary-embedded trust anchor.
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

// NewEphemeralKey generates a fresh Ed25519 private key for signing.
func NewEphemeralKey() (ed25519.PrivateKey, error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	return priv, err
}

// KeyFromSeedHex builds an Ed25519 private key from a hex-encoded 32-byte
// seed (the YORU_SIGNING_KEY form). Returns an error on a malformed seed so a
// typo fails loudly rather than silently falling back to an ephemeral key.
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

// Marshal returns the indented JSON encoding written alongside the binary.
func (m *Manifest) Marshal() ([]byte, error) {
	return json.MarshalIndent(m, "", "  ")
}

// Load reads and parses a manifest file without verifying it.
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

// LoadAndVerify reads a manifest and FAILS CLOSED unless every check passes:
// the schema version is supported, the signature verifies, and — when
// expectedPubKeyHex is non-empty — the manifest's public key matches that
// binary-embedded trust anchor (so a manifest re-signed with a different key
// is rejected, not merely one that was edited). This is the runtime's gate
// in governance Item 5.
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

// sortedCopy returns a sorted copy of s (nil stays nil so omitempty works).
func sortedCopy(s []string) []string {
	if len(s) == 0 {
		return nil
	}
	out := make([]string, len(s))
	copy(out, s)
	sort.Strings(out)
	return out
}
