package tokenrenewal

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/viper"
)

const keyToken = "token"

// errReadOnly the session file must not be changed
var errReadOnly = errors.New("the session file is read-only")

// readSettings parses the content of a session file
func readSettings(path string, data []byte) (*viper.Viper, error) {
	v := viper.New()
	v.SetConfigType(configType(path))
	if err := v.ReadConfig(bytes.NewReader(data)); err != nil {
		return nil, err
	}
	return v, nil
}

func configType(path string) string {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
	if ext == "" {
		return "json"
	}
	return ext
}

// readSessionFile reads the session file as it is now
func readSessionFile(path string) (*viper.Viper, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return readSettings(path, data)
}

const tempSuffix = ".tmp"

// tempPrefix starts the name of the new file while it is written
func tempPrefix(target string) string {
	return "." + filepath.Base(target) + ".c8y-token-"
}

// removeLeftovers removes the files of commands which were killed while they
// wrote the session file, as they have its password. The caller holds the lock.
func removeLeftovers(path string) {
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return
	}
	entries, err := os.ReadDir(filepath.Dir(target))
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, tempPrefix(target)) && strings.HasSuffix(name, tempSuffix) && entry.Type().IsRegular() {
			_ = os.Remove(filepath.Join(filepath.Dir(target), name))
		}
	}
}

// writeToken replaces the token of the session file and nothing else: the other
// fields, the comments, the order, the format and the mode of the file stay.
// The new file is written next to the old one and then renamed over it.
func writeToken(path string, token string) error {
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(target)
	if err != nil {
		return err
	}
	if info.Mode().Perm()&0o200 == 0 {
		return errReadOnly
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return err
	}
	updated, err := replaceToken(path, data, token)
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(target), tempPrefix(target)+"*"+tempSuffix)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	// with sudo the file has to stay with its user
	err = keepOwner(tmp, info)
	if err == nil {
		_, err = tmp.Write(updated)
	}
	if err == nil {
		err = tmp.Chmod(info.Mode().Perm())
		// Windows has no modes of files
		if errors.Is(err, errors.ErrUnsupported) {
			err = nil
		}
	}
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	// Windows does not replace a file which another process reads at this moment
	for attempt := 0; ; attempt++ {
		if err = os.Rename(tmp.Name(), target); err == nil || attempt >= 20 {
			return err
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// replaceToken returns data with token as the token of the session. A result is
// only used when it parses to the old settings with the new token.
func replaceToken(path string, data []byte, token string) ([]byte, error) {
	old, err := readSettings(path, data)
	if err != nil {
		// the message of a parser can quote the file, which has the password
		return nil, errors.New("could not read the session file")
	}
	oldToken := old.GetString(keyToken)
	want := old.AllSettings()
	want[keyToken] = token

	valid := func(candidate []byte) bool {
		v, err := readSettings(path, candidate)
		return err == nil && reflect.DeepEqual(v.AllSettings(), want)
	}
	insert := func(start, end int, text string) []byte {
		out := append([]byte{}, data[:start]...)
		out = append(out, text...)
		return append(out, data[end:]...)
	}
	values := []string{token, `"` + token + `"`}

	if oldToken != "" {
		for offset := 0; ; {
			i := bytes.Index(data[offset:], []byte(oldToken))
			if i < 0 {
				break
			}
			start := offset + i
			for _, value := range values {
				if candidate := insert(start, start+len(oldToken), value); valid(candidate) {
					return candidate, nil
				}
			}
			offset = start + 1
		}
		return nil, fmt.Errorf("the token was not found in the session file")
	}

	// an empty token
	empty := regexp.MustCompile(`(?im)(?:"token"|\btoken)[ \t]*[:=][ \t]*(""|''|)`)
	for _, m := range empty.FindAllSubmatchIndex(data, -1) {
		for _, value := range values {
			if candidate := insert(m[2], m[3], value); valid(candidate) {
				return candidate, nil
			}
		}
	}
	// no token yet
	quoted := `"` + token + `"`
	var candidates [][]byte
	switch configType(path) {
	case "json":
		if i := bytes.IndexByte(data, '{'); i >= 0 {
			candidates = append(candidates,
				insert(i+1, i+1, "\n  \"token\": "+quoted+","),
				insert(i+1, i+1, "\n  \"token\": "+quoted+"\n"))
		}
	case "toml":
		candidates = append(candidates, insert(0, 0, "token = "+quoted+"\n"))
	default:
		sep := ": "
		if t := configType(path); t != "yaml" && t != "yml" {
			sep = "="
		}
		newline := ""
		if len(data) > 0 && data[len(data)-1] != '\n' {
			newline = "\n"
		}
		candidates = append(candidates, insert(len(data), len(data), newline+"token"+sep+quoted+"\n"))
	}
	for _, candidate := range candidates {
		if valid(candidate) {
			return candidate, nil
		}
	}
	return nil, fmt.Errorf("could not add the token to the session file")
}
