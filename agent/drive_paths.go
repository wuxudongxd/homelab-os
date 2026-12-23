package main

import (
	"slices"
	"sync"

	"homelab-agent/internal/config"
	"homelab-agent/internal/drive"
)

type driveFileRoot struct {
	requireMount   bool
	requiredMount  string
	protectedPaths []string
	system         bool
	dataDir        string
	ID             string  `json:"id"`
	Label          string  `json:"label"`
	Subtitle       string  `json:"subtitle"`
	MountPoint     string  `json:"mountPoint"`
	Filesystem     string  `json:"filesystem"`
	Exists         bool    `json:"exists"`
	TotalGb        float64 `json:"totalGb"`
	UsedGb         float64 `json:"usedGb"`
	FreeGb         float64 `json:"freeGb"`
}

func toDriveRoot(r driveFileRoot) drive.Root {
	return drive.Root{
		RequireMount:   r.requireMount,
		RequiredMount:  r.requiredMount,
		ProtectedPaths: slices.Clone(r.protectedPaths),
		System:         r.system,
		DataDir:        r.dataDir,
		ID:             r.ID,
		Label:          r.Label,
		Subtitle:       r.Subtitle,
		MountPoint:     r.MountPoint,
		Filesystem:     r.Filesystem,
		Exists:         r.Exists,
		TotalGb:        r.TotalGb,
		UsedGb:         r.UsedGb,
		FreeGb:         r.FreeGb,
	}
}

func fromDriveRoot(r drive.Root) driveFileRoot {
	return driveFileRoot{
		requireMount:   r.RequireMount,
		requiredMount:  r.RequiredMount,
		protectedPaths: slices.Clone(r.ProtectedPaths),
		system:         r.System,
		dataDir:        r.DataDir,
		ID:             r.ID,
		Label:          r.Label,
		Subtitle:       r.Subtitle,
		MountPoint:     r.MountPoint,
		Filesystem:     r.Filesystem,
		Exists:         r.Exists,
		TotalGb:        r.TotalGb,
		UsedGb:         r.UsedGb,
		FreeGb:         r.FreeGb,
	}
}

func toDriveRoots(roots []driveFileRoot) []drive.Root {
	out := make([]drive.Root, len(roots))
	for i, r := range roots {
		out[i] = toDriveRoot(r)
	}
	return out
}

func fromDriveRoots(roots []drive.Root) []driveFileRoot {
	out := make([]driveFileRoot, len(roots))
	for i, r := range roots {
		out[i] = fromDriveRoot(r)
	}
	return out
}

var allowedDriveRoots = fromDriveRoots(drive.DefaultRoots())

func driveRootsFromSite(site *config.SiteConfig) []driveFileRoot {
	if site == nil || len(site.DriveRoots) == 0 {
		return allowedDriveRoots
	}
	return fromDriveRoots(drive.RootsFromSite(site))
}

func buildDriveFileRoots() []driveFileRoot {
	return fromDriveRoots(drive.BuildFileRoots(toDriveRoots(allowedDriveRoots)))
}

func isSubpath(base, target string) bool {
	return drive.IsSubpath(base, target)
}

func resolveSafeDrivePath(rootID, rawRel string) (driveFileRoot, string, string, string, int, string) {
	root, base, target, clean, status, msg := drive.ResolveSafeDrivePath(toDriveRoots(allowedDriveRoots), rootID, rawRel)
	return fromDriveRoot(root), base, target, clean, status, msg
}

func classifyPreviewKind(ext string) string {
	return drive.ClassifyPreviewKind(ext)
}

func safeInlineMime(ext string) string {
	return drive.SafeInlineMime(ext)
}

var driveFilesMu sync.Mutex

func isValidFileName(name string) bool {
	return drive.IsValidFileName(name)
}
