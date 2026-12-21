package docker

import (
	"context"
	"errors"
	"fmt"
	"sort"
)

// CleanOptions selects what to add on top of the safe default.
//
// The default (all false) only touches things that are cheap to recreate:
// stopped containers, dangling images (untagged leftovers), unused networks
// and the build cache. Anything that may hold data or that you still tag by
// name needs an explicit opt-in, because deleting it cannot be undone.
type CleanOptions struct {
	Images       bool // all images without containers, not only dangling ones
	Volumes      bool // anonymous (random-name) volumes that nothing uses
	NamedVolumes bool // every unused named volume: this is where databases live
	// BuildCache selects the build cache explicitly. The build cache is
	// already part of the default cleanup, so this changes nothing today;
	// the --build-cache flag exists so a command can say it on purpose.
	BuildCache bool
	// SelectedVolumes are exact volume names picked by the user. Unlike
	// NamedVolumes, this removes only those volumes.
	SelectedVolumes []string
}

// CleanCategory groups plan items; it is also the JSON value of "category".
type CleanCategory string

// Cleanup categories, declared in canonical order (see canonicalOrder).
const (
	CleanContainers       CleanCategory = "containers"
	CleanDanglingImages   CleanCategory = "dangling_images"
	CleanUnusedImages     CleanCategory = "unused_images"
	CleanNetworks         CleanCategory = "networks"
	CleanBuildCache       CleanCategory = "build_cache"
	CleanAnonymousVolumes CleanCategory = "anonymous_volumes"
	CleanNamedVolumes     CleanCategory = "named_volumes"
)

// categoryLabels are the Spanish titles of the categories (see CategoryLabel).
var categoryLabels = map[CleanCategory]string{
	CleanContainers:       "Contenedores detenidos",
	CleanDanglingImages:   "Imágenes colgantes",
	CleanUnusedImages:     "Imágenes sin uso",
	CleanNetworks:         "Redes sin uso",
	CleanBuildCache:       "Caché de build",
	CleanAnonymousVolumes: "Volúmenes anónimos",
	CleanNamedVolumes:     "Volúmenes con nombre",
}

// CategoryLabel returns the Spanish title of a category, shared by the CLI
// and the panel. Unknown categories come back as their raw value.
func CategoryLabel(c CleanCategory) string {
	if l, ok := categoryLabels[c]; ok {
		return l
	}
	return string(c)
}

// canonicalOrder fixes the order of CleanPlan.Categories, which is also the
// order shown to the user.
var canonicalOrder = []CleanCategory{
	CleanContainers, CleanDanglingImages, CleanUnusedImages, CleanNetworks,
	CleanBuildCache, CleanAnonymousVolumes, CleanNamedVolumes,
}

// CleanItem is one thing that would be deleted.
type CleanItem struct {
	Category CleanCategory `json:"category"`
	ID       string        `json:"id"`
	Name     string        `json:"name"`
	Size     int64         `json:"size"` // bytes; 0 when unknown
}

// CleanPlan is what a cleanup would delete, built before anything is touched
// so the user can see it and confirm.
type CleanPlan struct {
	Items      []CleanItem     `json:"items"`
	TotalSize  int64           `json:"total_size"`
	Categories []CleanCategory `json:"categories"`
}

// BuildCleanPlan lists what the options select. It only reads from the engine.
func BuildCleanPlan(ctx context.Context, svc Service, o CleanOptions) (CleanPlan, error) {
	var plan CleanPlan
	selected := map[CleanCategory]bool{
		CleanContainers: true,
		CleanNetworks:   true, // pruned by the engine; the Service cannot list networks
		CleanBuildCache: true, // always part of the default
	}
	if o.Images {
		selected[CleanUnusedImages] = true
	} else {
		selected[CleanDanglingImages] = true
	}
	if o.Volumes {
		selected[CleanAnonymousVolumes] = true
	}

	add := func(c CleanCategory, id, name string, size int64) {
		if size < 0 { // Docker reports -1 when it does not know
			size = 0
		}
		plan.Items = append(plan.Items, CleanItem{Category: c, ID: id, Name: name, Size: size})
		plan.TotalSize += size
	}

	// Stopped containers. Running, paused and restarting ones are never listed.
	containers, err := svc.ListContainers(ctx, true)
	if err != nil {
		return CleanPlan{}, err
	}
	for _, c := range containers {
		switch c.State {
		case StateExited, StateCreated, StateDead:
			add(CleanContainers, c.ID, c.Name, 0)
		}
	}

	// Images that no container uses (a stopped container still counts as use).
	images, err := svc.ListImages(ctx)
	if err != nil {
		return CleanPlan{}, err
	}
	for _, im := range images {
		if im.Containers != 0 {
			continue
		}
		name := im.ID
		if len(im.Tags) > 0 {
			name = im.Tags[0]
		}
		switch {
		case o.Images:
			add(CleanUnusedImages, im.ID, name, im.Size)
		case im.Dangling:
			add(CleanDanglingImages, im.ID, name, im.Size)
		}
	}

	du, err := svc.DiskUsage(ctx)
	if err != nil {
		return CleanPlan{}, err
	}
	if du.BuildCacheSize > 0 {
		add(CleanBuildCache, "build-cache", "build cache", du.BuildCacheSize)
	}

	volumes, err := svc.ListVolumes(ctx)
	if err != nil {
		return CleanPlan{}, err
	}
	pick := make(map[string]bool, len(o.SelectedVolumes))
	for _, n := range o.SelectedVolumes {
		pick[n] = true
	}
	byName := make(map[string]Volume, len(volumes))
	for _, v := range volumes {
		byName[v.Name] = v
	}
	// A volume the user named explicitly must exist and be free: say so
	// instead of silently skipping it.
	for _, n := range o.SelectedVolumes {
		v, ok := byName[n]
		if !ok {
			return CleanPlan{}, fmt.Errorf("el volumen %q no existe", n)
		}
		if v.InUse {
			return CleanPlan{}, fmt.Errorf("el volumen %q está en uso por un contenedor y no se puede eliminar", n)
		}
	}
	for _, v := range volumes {
		if v.InUse { // never, whatever the flags say
			continue
		}
		switch {
		case v.Anonymous && o.Volumes:
			add(CleanAnonymousVolumes, v.Name, v.Name, v.Size)
		case !v.Anonymous && (o.NamedVolumes || pick[v.Name]):
			selected[CleanNamedVolumes] = true
			add(CleanNamedVolumes, v.Name, v.Name, v.Size)
		}
	}
	if o.NamedVolumes {
		selected[CleanNamedVolumes] = true
	}

	for _, c := range canonicalOrder {
		if selected[c] {
			plan.Categories = append(plan.Categories, c)
		}
	}
	// Keep items grouped in the same canonical order (stable within a category).
	rank := make(map[CleanCategory]int, len(canonicalOrder))
	for i, c := range canonicalOrder {
		rank[c] = i
	}
	sort.SliceStable(plan.Items, func(i, j int) bool {
		return rank[plan.Items[i].Category] < rank[plan.Items[j].Category]
	})
	return plan, nil
}

// ExecuteCleanPlan carries out the plan in a safe order: containers, images,
// networks, build cache, volumes. It never prunes volumes (a prune could hit
// volumes that were not in the plan); each one is removed by name. A failing
// step does not stop the rest; the errors are joined and the bytes reclaimed
// so far are still returned.
func ExecuteCleanPlan(ctx context.Context, svc Service, p CleanPlan) (reclaimed uint64, err error) {
	has := make(map[CleanCategory]bool, len(p.Categories))
	for _, c := range p.Categories {
		has[c] = true
	}
	var errs []error
	step := func(n uint64, e error) {
		reclaimed += n
		if e != nil {
			errs = append(errs, e)
		}
	}

	if has[CleanContainers] {
		step(svc.PruneContainers(ctx))
	}
	if has[CleanDanglingImages] {
		step(svc.PruneImages(ctx, false))
	}
	if has[CleanUnusedImages] {
		step(svc.PruneImages(ctx, true))
	}
	if has[CleanNetworks] {
		step(0, svc.PruneNetworks(ctx))
	}
	if has[CleanBuildCache] {
		step(svc.PruneBuildCache(ctx))
	}
	for _, it := range p.Items {
		if it.Category != CleanAnonymousVolumes && it.Category != CleanNamedVolumes {
			continue
		}
		if e := svc.RemoveVolume(ctx, it.Name); e != nil {
			errs = append(errs, e)
			continue
		}
		if it.Size > 0 {
			reclaimed += uint64(it.Size)
		}
	}
	return reclaimed, errors.Join(errs...)
}
