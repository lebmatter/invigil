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

// setupTokenEnv holds the full Garage admin token for --setup-storage. It
// is read from the environment only, so it is not in the config file, the
// database or the process list, and the running server never has it.
const setupTokenEnv = "INVIGIL_STORAGE_SETUP_TOKEN"

// monitorTokenName names the read-only admin token setup makes.
const monitorTokenName = "invigil-monitor"

// runSetupStorage makes the Garage cluster ready (media.Setup) and saves
// the access key and read-only admin token in the database settings, where
// the server picks them up.
func runSetupStorage(co *core.Core, cfg *config.Config, singleNode bool, maxSize string, lo *log.Logger) error {
	token := os.Getenv(setupTokenEnv)
	if token == "" {
		return fmt.Errorf("%s is not set: give it Garage's admin token (admin_token in garage.toml)", setupTokenEnv)
	}
	limit, err := media.ParseSize(maxSize)
	if err != nil {
		return err
	}
	saved, err := co.GetSettings()
	if err != nil {
		return err
	}
	st := mergeStorage(cfg.Storage, saved.Storage)
	if !st.Enabled() {
		return errors.New("storage.bucket is not set")
	}
	if st.AdminEndpoint == "" {
		return errors.New("storage.admin_endpoint is not set: the URL of Garage's admin API")
	}
	if err := st.ValidateEndpoints(); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	res, err := media.Setup(ctx, media.NewAdmin(st.AdminEndpoint, token), media.SetupOptions{
		Bucket:           st.Bucket,
		MaxSize:          limit,
		SingleNode:       singleNode,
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
		Endpoint: st.Endpoint, Region: st.Region, Bucket: st.Bucket,
		AccessKey: st.AccessKey, SecretKey: st.SecretKey,
		AdminEndpoint: st.AdminEndpoint, AdminToken: st.AdminToken,
	}
	if err := co.SaveSettings(saved); err != nil {
		return err
	}
	lo.Printf("storage setup: done; bucket %s with access key %s, saved in the settings (a running server picks them up when it restarts)", st.Bucket, st.AccessKey)
	return nil
}

// mergeStorage takes the config file's storage settings and fills what it
// leaves empty from what was saved before (keys made by an earlier setup).
func mergeStorage(cfg media.GarageConfig, saved *models.StorageSettings) media.GarageConfig {
	if saved == nil {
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
func monitorTokenWorks(ctx context.Context, st media.GarageConfig) bool {
	if st.AdminToken == "" {
		return false
	}
	_, err := media.NewAdmin(st.AdminEndpoint, st.AdminToken).ClusterHealth(ctx)
	return err == nil
}
