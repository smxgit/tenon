package config

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strconv"
	"strings"

	"github.com/smxgit/tenon/internal/dotenv"
	"github.com/smxgit/tenon/internal/yaml"
)

// maxFileSize bounds configuration and secret files.
const maxFileSize = 1 << 20

func readFile(fsys fs.FS, name string) ([]byte, bool, error) {
	f, err := fsys.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("config: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFileSize+1))
	if err != nil {
		return nil, false, fmt.Errorf("config: read %s: %w", name, err)
	}
	if len(data) > maxFileSize {
		return nil, false, fmt.Errorf("config: %s is larger than %d bytes", name, maxFileSize)
	}
	return data, true, nil
}

// loadAppFiles reads base.yaml then base.json. A .yml file is an error
// rather than being silently ignored.
func (c *Config) loadAppFiles(fsys fs.FS, base string, rank int) error {
	if _, found, err := readFile(fsys, base+".yml"); err != nil {
		return err
	} else if found {
		return fmt.Errorf("config: %s.yml is not read; rename it to %s.yaml", base, base)
	}
	if data, found, err := readFile(fsys, base+".yaml"); err != nil {
		return err
	} else if found {
		if err := c.loadYAML(base+".yaml", data, rank); err != nil {
			return err
		}
	}
	if data, found, err := readFile(fsys, base+".json"); err != nil {
		return err
	} else if found {
		if err := c.loadJSON(base+".json", data, rank); err != nil {
			return err
		}
	}
	return nil
}

func (c *Config) loadYAML(name string, data []byte, rank int) error {
	root, err := yaml.Parse(data)
	if err != nil {
		var e *yaml.Error
		if errors.As(err, &e) {
			return fmt.Errorf("config: %s:%d:%d: %s", name, e.Line, e.Col, e.Msg)
		}
		return fmt.Errorf("config: %s: %w", name, err)
	}
	switch root.Kind {
	case yaml.Null:
		return nil
	case yaml.Mapping:
	default:
		return fmt.Errorf("config: %s:%d:%d: the document must be a mapping", name, root.Line, root.Col)
	}
	return c.flattenYAML(name, nil, root, rank)
}

func (c *Config) flattenYAML(name string, path []string, n *yaml.Node, rank int) error {
	origin := fmt.Sprintf("%s:%d:%d", name, n.Line, n.Col)
	switch n.Kind {
	case yaml.Null:
		c.set(path, "", origin, rank, false)
	case yaml.Scalar:
		c.set(path, n.Value, origin, rank, false)
	case yaml.Sequence:
		c.set(path, "", origin, rank, true)
		for i, it := range n.Items {
			if err := c.flattenYAML(name, append(path, strconv.Itoa(i)), it, rank); err != nil {
				return err
			}
		}
	case yaml.Mapping:
		if len(n.Pairs) == 0 && path != nil {
			c.set(path, "", origin, rank, false)
		}
		for _, p := range n.Pairs {
			segs, err := splitKey(p.Key)
			if err != nil || segs == nil {
				return fmt.Errorf("config: %s:%d:%d: invalid key %q", name, p.Line, p.Col, p.Key)
			}
			child := append(append([]string(nil), path...), segs...)
			if err := c.flattenYAML(name, child, p.Value, rank); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *Config) loadJSON(name string, data []byte, rank int) error {
	d := jsontext.NewDecoder(bytes.NewReader(data))
	pos := func() string {
		off := int(d.InputOffset())
		for off < len(data) && strings.IndexByte(" \t\r\n,:", data[off]) >= 0 {
			off++
		}
		line := 1 + bytes.Count(data[:off], []byte("\n"))
		col := off - bytes.LastIndexByte(data[:off], '\n')
		return fmt.Sprintf("%s:%d:%d", name, line, col)
	}
	wrap := func(err error) error { return fmt.Errorf("config: %s: %w", name, err) }

	var walk func(path []string) error
	walk = func(path []string) error {
		origin := pos()
		tok, err := d.ReadToken()
		if err != nil {
			return wrap(err)
		}
		switch tok.Kind() {
		case '{':
			if path == nil && d.PeekKind() == '}' {
				_, err := d.ReadToken()
				return err
			}
			if d.PeekKind() == '}' {
				c.set(path, "", origin, rank, false)
			}
			for d.PeekKind() != '}' {
				keyOrigin := pos()
				k, err := d.ReadToken()
				if err != nil {
					return wrap(err)
				}
				segs, err := splitKey(k.String())
				if err != nil || segs == nil {
					return fmt.Errorf("config: %s: invalid key %q", keyOrigin, k.String())
				}
				if err := walk(append(append([]string(nil), path...), segs...)); err != nil {
					return err
				}
			}
			_, err := d.ReadToken()
			return err
		case '[':
			if path == nil {
				return fmt.Errorf("config: %s: the document must be an object", origin)
			}
			c.set(path, "", origin, rank, true)
			for i := 0; d.PeekKind() != ']'; i++ {
				if err := walk(append(path, strconv.Itoa(i))); err != nil {
					return err
				}
			}
			_, err := d.ReadToken()
			return err
		case 'n':
			c.set(path, "", origin, rank, false)
		default:
			if path == nil {
				return fmt.Errorf("config: %s: the document must be an object", origin)
			}
			c.set(path, tok.String(), origin, rank, false)
		}
		return nil
	}
	if err := walk(nil); err != nil {
		return err
	}
	if _, err := d.ReadToken(); err != io.EOF {
		return fmt.Errorf("config: %s: unexpected content after the document", pos())
	}
	return nil
}

func (c *Config) loadDotEnv(fsys fs.FS, name string, rank int) error {
	data, found, err := readFile(fsys, name)
	if err != nil || !found {
		return err
	}
	entries, err := dotenv.Parse(data)
	if err != nil {
		var e *dotenv.Error
		if errors.As(err, &e) {
			return fmt.Errorf("config: %s:%d: %s", name, e.Line, e.Msg)
		}
		return fmt.Errorf("config: %s: %w", name, err)
	}
	for _, e := range entries {
		c.vars[e.Key] = e.Value
		if strings.HasPrefix(e.Key, EnvPrefix) && e.Key != ProfileVar {
			origin := fmt.Sprintf("%s:%d", name, e.Line)
			c.env = append(c.env, &envVar{name: e.Key, value: e.Value, origin: origin, rank: rank})
		}
	}
	return nil
}

// loadSecretDir reads one value per regular file, through os.Root so that
// no symbolic link can lead outside dir. A name with a dot is a dotted key
// (datasource.url); any other name is read like an environment variable
// (datasource_url or TENON_DATASOURCE_URL). Hidden files are skipped, which
// covers the ..data links of Kubernetes secret volumes.
func (c *Config) loadSecretDir(dir string, rank int) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("config: secret directory: %w", err)
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return fmt.Errorf("config: secret directory %s: %w", dir, err)
	}
	for _, de := range entries {
		name := de.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		fi, err := root.Stat(name)
		if err != nil {
			return fmt.Errorf("config: secret file %s: %w", name, err)
		}
		if !fi.Mode().IsRegular() {
			continue
		}
		if fi.Size() > maxFileSize {
			return fmt.Errorf("config: secret file %s is larger than %d bytes", name, maxFileSize)
		}
		data, err := root.ReadFile(name)
		if err != nil {
			return fmt.Errorf("config: secret file %s: %w", name, err)
		}
		val := strings.TrimRight(string(data), "\r\n")
		origin := "file " + dir + string(os.PathSeparator) + name
		if strings.Contains(name, ".") {
			path, err := splitKey(name)
			if err != nil {
				continue
			}
			c.set(path, val, origin, rank, false).lenient = true
			continue
		}
		envName := strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
		if !strings.HasPrefix(envName, EnvPrefix) {
			envName = EnvPrefix + envName
		}
		c.env = append(c.env, &envVar{name: envName, value: val, origin: origin, rank: rank, lenient: true})
	}
	return nil
}
