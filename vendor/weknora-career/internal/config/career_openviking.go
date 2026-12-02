package config

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"strings"
	"unicode"

	"github.com/google/uuid"
)

var ErrCareerOpenVikingConfig = errors.New("private OpenViking configuration invalid")

// Secrets are read from an operator-owned file, never YAML or a browser DTO.
// A configured deployment may pause writes while its cleanup worker continues.
type CareerOpenVikingConfig struct {
	Enabled      bool   `yaml:"enabled" json:"enabled"`
	Address      string `yaml:"address" json:"address"`
	DeploymentID string `yaml:"deployment_id" json:"deployment_id"`
}

func (c *CareerOpenVikingConfig) PrivateProjection() (bool, string, string, string, error) {
	if c == nil {
		return false, "", "", "", nil
	}
	if c.Address == "" && c.DeploymentID == "" && !c.Enabled {
		return false, "", "", "", nil
	}
	u, e := url.Parse(c.Address)
	id, ie := uuid.Parse(c.DeploymentID)
	if e != nil || ie != nil || id == uuid.Nil || id.String() != c.DeploymentID || u.Host == "" || u.User != nil || u.Opaque != "" || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || strings.ContainsFunc(c.Address, unicode.IsControl) {
		return false, "", "", "", ErrCareerOpenVikingConfig
	}
	ip := net.ParseIP(u.Hostname())
	if u.Scheme != "https" && (u.Scheme != "http" || ip == nil || !ip.IsLoopback()) {
		return false, "", "", "", ErrCareerOpenVikingConfig
	}
	key, e := projectionKeyFile(os.Getenv("CAREER_OPENVIKING_KEY_FILE"))
	if e != nil {
		return false, "", "", "", e
	}
	address := strings.TrimSuffix(c.Address, "/")
	// An explicit deployment identity distinguishes a replaced server at the same
	// URL. Key rotation within that deployment must not strand cleanup receipts.
	h := sha256.Sum256([]byte("weknora-career-openviking-v1\x00" + address + "\x00" + id.String()))
	return c.Enabled, address, hex.EncodeToString(h[:]), key, nil
}
func projectionKeyFile(path string) (string, error) {
	info, e := os.Lstat(path)
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return "", ErrCareerOpenVikingConfig
	}
	f, e := os.Open(path)
	if e != nil {
		return "", ErrCareerOpenVikingConfig
	}
	defer f.Close()
	opened, e := f.Stat()
	if e != nil || !os.SameFile(info, opened) {
		return "", ErrCareerOpenVikingConfig
	}
	b, e := io.ReadAll(io.LimitReader(f, 514))
	if e != nil || len(b) > 513 {
		return "", ErrCareerOpenVikingConfig
	}
	key := strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
	if len(key) < 32 || len(key) > 512 || strings.IndexFunc(key, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return "", ErrCareerOpenVikingConfig
	}
	return key, nil
}
