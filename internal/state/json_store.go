package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// writeAccountJSON persists a single account to {dir}/{id}.json.
// The directory is created if it doesn't exist.
func writeAccountJSON(dir string, acc *AccountCredentials) error {
	if dir == "" {
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(acc, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, acc.ID+".json"), data, 0o600)
}

// removeAccountJSON deletes {dir}/{id}.json. A missing file is not an error.
func removeAccountJSON(dir, id string) error {
	if dir == "" {
		return nil
	}
	err := os.Remove(filepath.Join(dir, id+".json"))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// loadAccountsFromDir reads every *.json file in dir and returns the decoded
// credentials. Unreadable or malformed files are skipped silently so a single
// corrupt backup never blocks startup.
func loadAccountsFromDir(dir string) ([]*AccountCredentials, error) {
	if dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var accounts []*AccountCredentials
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		acc := &AccountCredentials{}
		if err := json.Unmarshal(data, acc); err != nil {
			continue
		}
		if acc.ID != "" {
			accounts = append(accounts, acc)
		}
	}
	return accounts, nil
}
