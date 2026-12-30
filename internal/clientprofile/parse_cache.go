package clientprofile

import (
	"crypto/sha256"
	"sync"
)

// A refresh of a 7000-node subscription parsed the same YAML three times:
// prepareContent, the validating compose, and the compose the data plane's
// apply asks for through ClientDocument (#193). The profile content parses
// once; every caller gets its own deep copy, because Compose edits the map in
// place.

// profileParses remembers the last profile content parsed. One entry: the
// active profile, or the content a refresh just downloaded.
var profileParses parseCache

type parseCache struct {
	mu     sync.Mutex
	key    [sha256.Size]byte
	config map[string]any
}

// parseProfile is ParseConfig for a profile's content, served from the cache
// when the content is the one parsed last.
func parseProfile(content []byte) (map[string]any, error) {
	return profileParses.parse(content)
}

func (c *parseCache) parse(content []byte) (map[string]any, error) {
	key := sha256.Sum256(content)
	c.mu.Lock()
	if c.config != nil && c.key == key {
		config := c.config
		c.mu.Unlock()
		return cloneValue(config).(map[string]any), nil
	}
	c.mu.Unlock()
	config, err := ParseConfig(content)
	if err != nil {
		return nil, err
	}
	kept := cloneValue(config).(map[string]any)
	c.mu.Lock()
	c.key, c.config = key, kept
	c.mu.Unlock()
	return config, nil
}

// cloneValue deep-copies what ParseConfig and Compose produce: maps, lists
// and scalars. Scalars are values, so they are shared.
func cloneValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		copied := make(map[string]any, len(typed))
		for key, item := range typed {
			copied[key] = cloneValue(item)
		}
		return copied
	case []any:
		copied := make([]any, len(typed))
		for index, item := range typed {
			copied[index] = cloneValue(item)
		}
		return copied
	case []string:
		return append([]string(nil), typed...)
	default:
		return value
	}
}

// clone deep-copies a composed document, so the data plane compiler can
// edit its copy while another caller holds the same document.
func (d Document) clone() Document {
	if d.Config != nil {
		d.Config = cloneValue(d.Config).(map[string]any)
	}
	d.RuleSources = append([]string(nil), d.RuleSources...)
	return d
}
