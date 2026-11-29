package main

import (
	"encoding/json"
	"fmt"
	"hash/crc32"
	"log"
	"os"
	"sync"
)

// photoCache remembers the Telegram file id of every banner already uploaded.
// A screen with a known id opens at once; without it the bot has to upload a
// 2560 px picture first. The ids are kept on disk, so a restart or an update
// does not make every first tap slow again.
type photoCache struct {
	mu   sync.Mutex
	path string
	ids  map[string]string // banner key to file id
	keys sync.Map          // media path to its key
}

func loadPhotoCache(path string) *photoCache {
	c := &photoCache{path: path, ids: map[string]string{}}
	if data, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(data, &c.ids); err != nil {
			log.Printf("photo ids: %v", err)
			c.ids = map[string]string{}
		}
	}
	return c
}

// key names a banner by its contents as well as its path: a redrawn picture
// gets a new key, so the old upload is never shown in its place.
func (c *photoCache) key(path string) string {
	if k, ok := c.keys.Load(path); ok {
		return k.(string)
	}
	data, err := mediaFiles.ReadFile(path)
	if err != nil {
		return path
	}
	k := fmt.Sprintf("%s@%08x", path, crc32.ChecksumIEEE(data))
	c.keys.Store(path, k)
	return k
}

func (c *photoCache) Load(path string) (string, bool) {
	k := c.key(path)
	c.mu.Lock()
	defer c.mu.Unlock()
	id, ok := c.ids[k]
	return id, ok
}

func (c *photoCache) Store(path, id string) {
	k := c.key(path)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ids[k] == id {
		return
	}
	c.ids[k] = id
	if c.path == "" {
		return
	}
	if err := writeJSON(c.path, c.ids); err != nil {
		log.Printf("save photo ids: %v", err)
	}
}
