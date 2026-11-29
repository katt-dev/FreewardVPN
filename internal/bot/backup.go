package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// backupsKept is how many daily copies stay on the server itself.
const backupsKept = 14

// backupHour is when the daily copy is made, Moscow time: the quietest hour.
const backupHour = 4

// packData puts every file from the data folder into one .tar.gz, leaving
// out the folder of earlier copies.
func packData(dir string) ([]byte, error) {
	var out bytes.Buffer
	zipped := gzip.NewWriter(&out)
	archive := tar.NewWriter(zipped)
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == backupFolder && path != dir {
			return filepath.SkipDir
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		name, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		header := &tar.Header{Name: filepath.ToSlash(name), Mode: 0o600, Size: int64(len(data)), ModTime: time.Now()}
		if err := archive.WriteHeader(header); err != nil {
			return err
		}
		_, err = archive.Write(data)
		return err
	})
	if err == nil {
		err = archive.Close()
	}
	if err == nil {
		err = zipped.Close()
	}
	return out.Bytes(), err
}

// backupFolder sits inside the data folder, where the bot may write, and is
// skipped when packing so one copy never holds the one before.
const backupFolder = "backups"

func (a *App) backupDir() string {
	return filepath.Join(a.cfg.DataDir, backupFolder)
}

// backup saves a copy on the server. The daily copy stays there; only /backup
// sends one to the owner in Telegram, when they ask for it. The file holds keys
// and panel passwords, so it goes to nobody else.
func (a *App) backup(ctx context.Context, now time.Time, send bool) error {
	data, err := packData(a.cfg.DataDir)
	if err != nil {
		return err
	}
	name := "freeward-" + now.In(moscow).Format("2006-01-02-1504") + ".tar.gz"
	dir := a.backupDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
		return err
	}
	a.pruneBackups(dir)
	if !send || a.cfg.AdminID == 0 || a.bot == nil {
		return nil
	}
	_, err = a.bot.SendDocument(ctx, &bot.SendDocumentParams{
		ChatID:   a.cfg.AdminID,
		Document: &models.InputFileUpload{Filename: name, Data: bytes.NewReader(data)},
		Caption: fmt.Sprintf("Backup: %d users. Keys and passwords are inside, do not forward it.",
			a.users.Len()),
		DisableNotification: true,
	})
	return err
}

// pruneBackups drops the oldest copies beyond the ones kept.
func (a *App) pruneBackups(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var names []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "freeward-") && strings.HasSuffix(e.Name(), ".tar.gz") {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	for len(names) > backupsKept {
		if err := os.Remove(filepath.Join(dir, names[0])); err != nil {
			log.Printf("prune backup: %v", err)
		}
		names = names[1:]
	}
}

// dailyBackup runs from the hourly job and makes one copy a day.
func (a *App) dailyBackup(ctx context.Context, now time.Time) {
	local := now.In(moscow)
	day := local.Format("2006-01-02")
	if local.Hour() != backupHour || a.lastBackup == day {
		return
	}
	a.lastBackup = day
	if err := a.backup(ctx, now, false); err != nil {
		log.Printf("backup: %v", err)
		a.alert("Daily backup failed: " + err.Error())
	}
}
