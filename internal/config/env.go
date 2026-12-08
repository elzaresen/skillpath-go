// Package config loads settings such as the Anthropic API key from .env files.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/joho/godotenv"
)

// FromShell marks a variable that was already set before any file was read.
const FromShell = "shell environment"

// EnvFile describes one .env file that was read.
type EnvFile struct {
	Path string
	// TooOpen is true when other users can read the file.
	TooOpen bool
}

// Loaded reports which files were read and where each variable came from.
type Loaded struct {
	Files  []EnvFile
	Source map[string]string // variable name → file path or FromShell
}

// DefaultEnvFiles returns the files read when --env-file isn't given:
// ./.env first, then .env in the skillpath config directory.
func DefaultEnvFiles(configDir string) []string {
	return []string{".env", filepath.Join(configDir, ".env")}
}

// LoadEnv reads the given .env files in order and sets every variable that
// isn't already set: the shell wins over files, and earlier files win over
// later ones. Missing files are skipped unless required is true.
func LoadEnv(paths []string, required bool) (Loaded, error) {
	l := Loaded{Source: map[string]string{}}
	for _, path := range paths {
		info, err := os.Stat(path)
		if errors.Is(err, fs.ErrNotExist) && !required {
			continue
		}
		if err != nil {
			return l, fmt.Errorf("env file: %w", err)
		}
		vars, err := godotenv.Read(path)
		if err != nil {
			return l, fmt.Errorf("parse %s: %w", path, err)
		}
		l.Files = append(l.Files, EnvFile{Path: path, TooOpen: info.Mode().Perm()&0o077 != 0})
		for k, v := range vars {
			if _, set := os.LookupEnv(k); set {
				if _, known := l.Source[k]; !known {
					l.Source[k] = FromShell
				}
				continue
			}
			if err := os.Setenv(k, v); err != nil {
				return l, err
			}
			l.Source[k] = path
		}
	}
	return l, nil
}

// SourceOf says where a variable came from: a file, the shell, or "" if unset.
func (l Loaded) SourceOf(key string) string {
	if src, ok := l.Source[key]; ok {
		return src
	}
	if _, ok := os.LookupEnv(key); ok {
		return FromShell
	}
	return ""
}

// Mask hides a secret, keeping only its last four characters.
func Mask(secret string) string {
	if len(secret) <= 8 {
		return "****"
	}
	return "…" + secret[len(secret)-4:]
}
