package repoverify

import (
	"bytes"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"strconv"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// Shape of the registration file (PLAT-DATA-39).
const (
	RegistrationFilePath       = ".hypershell/registration.yaml"
	RegistrationAPIVersion     = "hypershell.redhat.io/v1"
	RegistrationKind           = "RepositoryRegistration"
	MaxRegistrationFileBytes   = 64 * 1024
	maxRegistrationEntries     = 50
	maxRegistrationChallenge   = 128
	maxRegistrationOwners      = 20
	maxRegistrationOwnerLength = 255
)

// RegistrationEntry is one entry of spec.registrations.
type RegistrationEntry struct {
	Instance     string
	RepositoryID uint64
	Challenge    string
	Owners       []string
}

// RegistrationFile is a valid registration file.
type RegistrationFile struct {
	Entries []RegistrationEntry
}

type rawRegistrationFile struct {
	APIVersion yamlString `yaml:"apiVersion"`
	Kind       yamlString `yaml:"kind"`
	Spec       *struct {
		Registrations []rawRegistrationEntry `yaml:"registrations"`
	} `yaml:"spec"`
}

type rawRegistrationEntry struct {
	Instance     yamlString   `yaml:"instance"`
	RepositoryID yaml.Node    `yaml:"repository_id"`
	Challenge    yamlString   `yaml:"challenge"`
	Owners       []yamlString `yaml:"owners"`
}

// yamlString is a YAML string scalar. The schema of PLAT-DATA-39 says these
// fields are strings, so a number, a boolean, or a null that yaml.v3 would
// otherwise convert to a Go string is refused.
type yamlString string

func (s *yamlString) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.ScalarNode || n.Tag != "!!str" {
		return errors.New("a string field holds a value that is not a string")
	}
	*s = yamlString(n.Value)
	return nil
}

// ParseRegistrationFile validates raw as the registration file of
// PLAT-DATA-39. The error says why the file is invalid; it never quotes a
// challenge.
func ParseRegistrationFile(raw []byte) (*RegistrationFile, error) {
	if len(raw) > MaxRegistrationFileBytes {
		return nil, errors.New("the file is larger than 64 KiB")
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	var doc rawRegistrationFile
	if err := dec.Decode(&doc); err != nil {
		return nil, errors.New("the file is not one YAML document of the registration shape")
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, errors.New("the file has more than one YAML document")
	}
	if string(doc.APIVersion) != RegistrationAPIVersion {
		return nil, fmt.Errorf("apiVersion must be %s", RegistrationAPIVersion)
	}
	if string(doc.Kind) != RegistrationKind {
		return nil, fmt.Errorf("kind must be %s", RegistrationKind)
	}
	if doc.Spec == nil || len(doc.Spec.Registrations) < 1 || len(doc.Spec.Registrations) > maxRegistrationEntries {
		return nil, errors.New("spec.registrations must have 1 to 50 entries")
	}
	out := &RegistrationFile{Entries: make([]RegistrationEntry, 0, len(doc.Spec.Registrations))}
	for i, e := range doc.Spec.Registrations {
		instance, err := NormalizeInstanceURL(string(e.Instance))
		if err != nil || e.Instance == "" {
			return nil, fmt.Errorf("spec.registrations[%d].instance must be an absolute https URL", i)
		}
		id, err := parseRepositoryID(e.RepositoryID)
		if err != nil {
			return nil, fmt.Errorf("spec.registrations[%d].repository_id %s", i, err)
		}
		if e.Challenge == "" || utf8.RuneCountInString(string(e.Challenge)) > maxRegistrationChallenge {
			return nil, fmt.Errorf("spec.registrations[%d].challenge must be 1 to 128 characters", i)
		}
		if len(e.Owners) < 1 || len(e.Owners) > maxRegistrationOwners {
			return nil, fmt.Errorf("spec.registrations[%d].owners must have 1 to 20 usernames", i)
		}
		seen := map[string]bool{}
		owners := make([]string, 0, len(e.Owners))
		for _, o := range e.Owners {
			owner := string(o)
			if owner == "" || utf8.RuneCountInString(owner) > maxRegistrationOwnerLength {
				return nil, fmt.Errorf("spec.registrations[%d].owners must be non-empty usernames of at most 255 characters", i)
			}
			if seen[owner] {
				return nil, fmt.Errorf("spec.registrations[%d].owners must be distinct", i)
			}
			seen[owner] = true
			owners = append(owners, owner)
		}
		out.Entries = append(out.Entries, RegistrationEntry{Instance: instance, RepositoryID: id, Challenge: string(e.Challenge), Owners: owners})
	}
	return out, nil
}

// parseRepositoryID accepts a YAML integer or a string of decimal digits.
func parseRepositoryID(n yaml.Node) (uint64, error) {
	if n.Kind != yaml.ScalarNode || (n.Tag != "!!int" && n.Tag != "!!str") || n.Value == "" {
		return 0, errors.New("must be an integer or a string of decimal digits")
	}
	for _, c := range n.Value {
		if c < '0' || c > '9' {
			return 0, errors.New("must be an integer or a string of decimal digits")
		}
	}
	id, err := strconv.ParseUint(n.Value, 10, 64)
	if err != nil {
		return 0, errors.New("is out of range")
	}
	return id, nil
}

// MatchEntry returns the first entry that matches the registration
// (PLAT-DATA-39, "Matching entry"): the normalized instance equals
// instanceURL, repository_id equals forgeRepositoryID as a decimal value, and
// the challenge equals challenge, compared in constant time.
func (f *RegistrationFile) MatchEntry(instanceURL, forgeRepositoryID, challenge string) (*RegistrationEntry, bool) {
	if f == nil || instanceURL == "" || challenge == "" {
		return nil, false
	}
	recorded, err := strconv.ParseUint(forgeRepositoryID, 10, 64)
	if err != nil {
		return nil, false
	}
	for i := range f.Entries {
		e := &f.Entries[i]
		instanceOK := e.Instance == instanceURL
		idOK := e.RepositoryID == recorded
		challengeOK := subtle.ConstantTimeCompare([]byte(e.Challenge), []byte(challenge)) == 1
		if instanceOK && idOK && challengeOK {
			return e, true
		}
	}
	return nil, false
}

// HasEntryFor reports whether the file has an entry whose repository_id equals
// forgeRepositoryID as a decimal value and whose challenge equals challenge,
// compared in constant time. It does not check the instance or the owners: it
// decides only which pull request is shown (PLAT-DATA-40, "Pull request
// detection"), never a verification.
func (f *RegistrationFile) HasEntryFor(forgeRepositoryID, challenge string) bool {
	if f == nil || challenge == "" {
		return false
	}
	recorded, err := strconv.ParseUint(forgeRepositoryID, 10, 64)
	if err != nil {
		return false
	}
	found := false
	for i := range f.Entries {
		e := &f.Entries[i]
		idOK := e.RepositoryID == recorded
		challengeOK := subtle.ConstantTimeCompare([]byte(e.Challenge), []byte(challenge)) == 1
		if idOK && challengeOK {
			found = true
		}
	}
	return found
}
