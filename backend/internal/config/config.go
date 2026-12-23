package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"

	"stitch/internal/datafile"
	"stitch/internal/models"
)

var (
	mutex    sync.RWMutex
	file     string
	fileOnce sync.Once
)

func configFile() string {
	fileOnce.Do(func() {
		if file == "" {
			file = DataFile("config.json")
		}
	})
	return file
}

// load returns an empty config when the file does not exist yet, and an error when it cannot be read.
func load() (models.Config, error) {
	cfg := models.Config{Repos: []models.Repo{}}
	data, err := os.ReadFile(configFile())
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &cfg)
	}
	if err != nil {
		return models.Config{Repos: []models.Repo{}}, fmt.Errorf("could not read %s: %w", configFile(), err)
	}
	if cfg.Repos == nil {
		cfg.Repos = []models.Repo{}
	}
	return cfg, nil
}

// Read loads the workspace config from disk. To change it, use Update.
func Read() models.Config {
	mutex.RLock()
	defer mutex.RUnlock()

	cfg, err := load()
	if err != nil {
		fmt.Printf("Error reading config: %v\n", err)
	}
	return cfg
}

// Update applies change to the config and saves it, locked against other Stitch processes.
// Nothing is saved if the file cannot be read or change returns an error. change must not
// call Read or Update.
func Update(change func(*models.Config) error) error {
	mutex.Lock()
	defer mutex.Unlock()

	unlock, err := datafile.Lock(configFile())
	if err != nil {
		return err
	}
	defer unlock()
	cfg, err := load()
	if err != nil {
		return err
	}
	if err := change(&cfg); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return datafile.Write(configFile(), data)
}
