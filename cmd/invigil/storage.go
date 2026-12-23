package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/lebmatter/invigil/internal/config"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/media"
	"github.com/lebmatter/invigil/models"
)

// setupTokenEnv holds the full Garage admin token that setup uses. It is
// read from the environment only, so it is not in the config file, the
// database or the process list, and the running server never has it.
const setupTokenEnv = "INVIGIL_STORAGE_SETUP_TOKEN"

// monitorTokenName names the read-only admin token setup makes.
const monitorTokenName = "invigil-monitor"

// garageWait is how long setup waits for a Garage that is still starting.
const garageWait = 2 * time.Minute

// setupStorage makes the Garage cluster ready (media.Setup) and saves the
// access key and read-only admin token in the database settings, where the
// server picks them up. --install and --upgrade run it on their own
// (explicit false): with no bucket configured, or no setup token, it only
// says so. --setup-storage (explicit true) insists on both. The other
// providers need no setup: a directory is made when the server starts,
// and an S3 or R2 bucket is made in its own console.
func setupStorage(co *core.Core, cfg *config.Config, explicit bool, lo *log.Logger) error {
	saved, err := co.GetSettings()
	if err != nil {
		return err
	}
	st := mergeStorage(cfg.Storage, saved.Storage)
	token := os.Getenv(setupTokenEnv)
	if kind := st.Kind(); kind != media.ProviderGarage {
		if explicit {
			return fmt.Errorf("--setup-storage sets up Garage, and storage.provider is %q", kind)
		}
		if err := st.ValidateEndpoints(); err != nil {
			return err
		}
		switch kind {
		case media.ProviderFilesystem:
			lo.Printf("storage: recordings are kept in the directory %s", st.DiskPath())
		case media.ProviderNone:
			lo.Println("storage: recordings are off (storage.provider \"none\")")
		default:
			lo.Printf("storage: recordings are kept in the %s bucket %s", kind, st.Bucket)
		}
		return nil
	}
	switch {
	case !st.Enabled() && explicit:
		return errors.New("storage.bucket is not set")
	case !st.Enabled():
		lo.Println("storage: no bucket configured; recordings are off")
		return nil
	case token == "" && explicit:
		return fmt.Errorf("%s is not set: give it Garage's admin token (admin_token in garage.toml)", setupTokenEnv)
	case token == "" && st.HasKeys():
		lo.Printf("storage: bucket %s has its access key; set %s to have it checked and repaired", st.Bucket, setupTokenEnv)
		return nil
	case token == "":
		lo.Printf("storage: WARNING: bucket %s is configured but not set up, so recordings cannot be stored. Set %s to Garage's admin token and run --install again.", st.Bucket, setupTokenEnv)
		return nil
	case st.AdminEndpoint == "":
		return errors.New("storage.admin_endpoint is not set: the URL of Garage's admin API")
	}
	if err := st.ValidateEndpoints(); err != nil {
		return err
	}
	limit, err := media.ParseSize(st.MaxSize)
	if err != nil {
		return fmt.Errorf("storage.max_size: %w", err)
	}

	admin := media.NewAdmin(st.AdminEndpoint, token)
	wctx, wcancel := context.WithTimeout(context.Background(), garageWait)
	defer wcancel()
	if err := media.WaitReady(wctx, admin, lo.Printf); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	res, err := media.Setup(ctx, admin, media.SetupOptions{
		Bucket:           st.Bucket,
		MaxSize:          limit,
		AccessKeyID:      st.AccessKey,
		MonitorTokenName: monitorTokenName,
		NewMonitorToken:  !monitorTokenWorks(ctx, st),
		Logf:             lo.Printf,
	})
	if err != nil {
		return err
	}
	if res.SecretKey != "" {
		st.AccessKey, st.SecretKey = res.AccessKeyID, res.SecretKey
	}
	if res.MonitorToken != "" {
		st.AdminToken = res.MonitorToken
	}
	if err := st.Validate(); err != nil {
		return err
	}
	saved.Storage = &models.StorageSettings{
		Provider: media.ProviderGarage, MaxSize: st.MaxSize,
		Endpoint: st.Endpoint, Region: st.Region, Bucket: st.Bucket,
		AccessKey: st.AccessKey, SecretKey: st.SecretKey,
		AdminEndpoint: st.AdminEndpoint, AdminToken: st.AdminToken,
	}
	if err := co.SaveSettings(saved); err != nil {
		return err
	}
	lo.Printf("storage: ready; bucket %s with access key %s, saved in the settings", st.Bucket, st.AccessKey)
	return nil
}

// mergeStorage takes the config file's storage settings and fills what it
// leaves empty from what was saved before (keys made by an earlier setup).
//
// Saved settings for another provider than the config file's are left
// out: they are an admin's choice in Admin > Settings, and setup is only
// for Garage.
func mergeStorage(cfg media.StorageConfig, saved *models.StorageSettings) media.StorageConfig {
	if saved == nil {
		return cfg
	}
	if cfg.Provider == "" && cfg.Bucket == "" && saved.Provider != "" {
		// The config file chose nothing: the saved choice stands.
		cfg.Provider = saved.Provider
	}
	savedKind := (media.StorageConfig{Provider: saved.Provider, Bucket: saved.Bucket}).Kind()
	if cfg.Kind() != savedKind {
		return cfg
	}
	fill := func(dst *string, v string) {
		if *dst == "" {
			*dst = v
		}
	}
	fill(&cfg.Endpoint, saved.Endpoint)
	fill(&cfg.Region, saved.Region)
	fill(&cfg.Bucket, saved.Bucket)
	fill(&cfg.AdminEndpoint, saved.AdminEndpoint)
	fill(&cfg.MaxSize, saved.MaxSize)
	if cfg.AccessKey == "" && cfg.SecretKey == "" {
		cfg.AccessKey, cfg.SecretKey = saved.AccessKey, saved.SecretKey
	}
	if cfg.AdminToken == "" && cfg.AdminEndpoint == saved.AdminEndpoint {
		cfg.AdminToken = saved.AdminToken
	}
	return cfg
}

// monitorTokenWorks reports whether the saved read-only token still reads
// the cluster's health; if not, setup makes a new one.
func monitorTokenWorks(ctx context.Context, st media.StorageConfig) bool {
	if st.AdminToken == "" {
		return false
	}
	_, err := media.NewAdmin(st.AdminEndpoint, st.AdminToken).ClusterHealth(ctx)
	return err == nil
}
