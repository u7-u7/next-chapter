package service

import (
	"context"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/Tencent/WeKnora/internal/utils"
)

// Every service instance in this process shares admission. A second instance
// must not bypass the personal limit or turn immediate checks into a queue.
var careerResourceAdmission = struct {
	sync.Mutex
	active int
	owners map[types.CareerScope]bool
}{owners: map[types.CareerScope]bool{}}

func takeCareerResourceCheck(scope types.CareerScope) (func(), bool) {
	careerResourceAdmission.Lock()
	defer careerResourceAdmission.Unlock()
	if careerResourceAdmission.active >= 8 || careerResourceAdmission.owners[scope] {
		return nil, false
	}
	careerResourceAdmission.active++
	careerResourceAdmission.owners[scope] = true
	return func() {
		careerResourceAdmission.Lock()
		defer careerResourceAdmission.Unlock()
		careerResourceAdmission.active--
		delete(careerResourceAdmission.owners, scope)
	}, true
}

type careerRoadmapResourceService struct {
	repo    interfaces.CareerRoadmapRepository
	checker interfaces.CareerRoadmapResourceChecker
	enabled bool
}

func NewCareerRoadmapResourceService(repo interfaces.CareerRoadmapRepository, checker interfaces.CareerRoadmapResourceChecker, cfg config.CareerRoadmapResourceConfig) interfaces.CareerRoadmapResourceService {
	return &careerRoadmapResourceService{repo: repo, checker: checker, enabled: cfg.Enabled}
}

func (s *careerRoadmapResourceService) saved(ctx context.Context, id string, revision int64) (*types.CareerRoadmapView, error) {
	if s == nil || s.repo == nil {
		return nil, types.ErrCareerResourceCheckUnavailable
	}
	view, e := s.repo.Get(ctx, id, 0)
	if e != nil {
		return nil, e
	}
	if view == nil || view.ID != id || view.Revision != revision {
		return nil, types.ErrCareerConflict
	}
	return view, nil
}

func resourceRequestIdentity(ctx context.Context, id string, revision int64) error {
	if e := roadmapCAS(ctx, id, revision); e != nil {
		return e
	}
	if revision > types.CareerRoadmapMaxRevisions {
		return types.ErrCareerRoadmapInvalid
	}
	return nil
}

func (s *careerRoadmapResourceService) Capabilities(ctx context.Context, id string, revision int64) (*types.CareerRoadmapResourceCapabilities, error) {
	if e := resourceRequestIdentity(ctx, id, revision); e != nil {
		return nil, e
	}
	call, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if _, e := s.saved(call, id, revision); e != nil {
		return nil, e
	}
	if e := call.Err(); e != nil {
		return nil, e
	}
	v := &types.CareerRoadmapResourceCapabilities{RoadmapID: id, Revision: revision, Available: s.enabled && s.checker != nil, TimeoutSeconds: 8, MaxRedirects: 3, Scope: "reachability_only"}
	if !v.Available {
		v.Reason = "disabled"
	}
	return v, nil
}

func resourceSelectionShape(ctx context.Context, selection types.CareerRoadmapResourceSelection) error {
	if selection.ResourceIndex < 0 || selection.ResourceIndex >= types.CareerRoadmapMaxResources {
		return types.ErrCareerRoadmapInvalid
	}
	switch selection.Kind {
	case "task":
		if compositionIdentity(ctx, selection.TaskID) != nil {
			return types.ErrCareerRoadmapInvalid
		}
	case "generation_seed":
		if selection.TaskID != "" {
			return types.ErrCareerRoadmapInvalid
		}
	default:
		return types.ErrCareerRoadmapInvalid
	}
	return nil
}

func savedResource(view *types.CareerRoadmapView, selection types.CareerRoadmapResourceSelection) (types.CareerRoadmapResource, error) {
	resources := []types.CareerRoadmapResource{}
	if selection.Kind == "generation_seed" && view.GenerationSeed != nil {
		resources = view.GenerationSeed.Resources
	}
	if selection.Kind == "task" {
		for _, task := range view.Tasks {
			if task.ID == selection.TaskID {
				resources = task.Resources
				break
			}
		}
	}
	if selection.ResourceIndex < 0 || selection.ResourceIndex >= len(resources) {
		return types.CareerRoadmapResource{}, types.ErrCareerRoadmapInvalid
	}
	return resources[selection.ResourceIndex], nil
}

func (s *careerRoadmapResourceService) Check(ctx context.Context, id string, in types.CareerRoadmapResourceCheckWrite) (*types.CareerRoadmapResourceCheck, error) {
	if e := resourceRequestIdentity(ctx, id, in.ExpectedRevision); e != nil {
		return nil, e
	}
	if !in.ExplicitConfirm || resourceSelectionShape(ctx, in.Selection) != nil {
		return nil, types.ErrCareerRoadmapInvalid
	}
	// Network gets eight seconds; the same caller-bound overall context leaves
	// time for current owner/source authorization after a transport timeout.
	call, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	before, e := s.saved(call, id, in.ExpectedRevision)
	if e != nil {
		return nil, e
	}
	if !s.enabled || s.checker == nil {
		return nil, types.ErrCareerResourceCheckUnavailable
	}
	resource, e := savedResource(before, in.Selection)
	if e != nil {
		return nil, e
	}
	scope, e := types.CareerScopeFromContext(ctx)
	if e != nil {
		return nil, e
	}
	release, admitted := takeCareerResourceCheck(scope)
	if !admitted {
		return nil, types.ErrCareerResourceCheckBusy
	}
	defer release()
	return s.probe(call, id, in, resource)
}

func (s *careerRoadmapResourceService) probe(ctx context.Context, id string, in types.CareerRoadmapResourceCheckWrite, resource types.CareerRoadmapResource) (*types.CareerRoadmapResourceCheck, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	network, stop := context.WithTimeout(ctx, 8*time.Second)
	probe := s.checker.Check(network, resource.URL)
	stop()
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	after, e := s.saved(ctx, id, in.ExpectedRevision)
	if e != nil {
		return nil, e
	}
	current, e := savedResource(after, in.Selection)
	if e != nil || current != resource {
		return nil, types.ErrCareerConflict
	}
	if !safeResourceProbe(probe) {
		return nil, types.ErrCareerResourceCheckUnavailable
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	return &types.CareerRoadmapResourceCheck{RoadmapID: id, Revision: in.ExpectedRevision, Selection: in.Selection, Resource: resource, CareerRoadmapResourceProbe: probe, CheckedAt: time.Now().UTC(), Scope: "reachability_only"}, nil
}

func safeResourceProbe(v types.CareerRoadmapResourceProbe) bool {
	if v.Method != "none" && v.Method != "HEAD" && v.Method != "GET" || v.RedirectCount < 0 || v.RedirectCount > 3 || v.HTTPStatus != 0 && (v.HTTPStatus < 100 || v.HTTPStatus > 599) {
		return false
	}
	if v.Method == "none" && (v.HTTPStatus != 0 || v.RedirectCount != 0 || v.FinalOrigin != "") || v.FinalOrigin != "" && !safeResourceOrigin(v.FinalOrigin) || v.HTTPStatus != 0 && v.FinalOrigin == "" {
		return false
	}
	switch v.Status {
	case "reachable":
		return v.HTTPStatus >= 200 && v.HTTPStatus <= 299
	case "not_found":
		return v.HTTPStatus == 404 || v.HTTPStatus == 410
	case "access_restricted":
		return v.HTTPStatus == 401 || v.HTTPStatus == 403 || v.HTTPStatus == 407 || v.HTTPStatus == 451
	case "rate_limited":
		return v.HTTPStatus == 429
	case "server_error":
		return v.HTTPStatus >= 500 && v.HTTPStatus <= 599
	case "http_error":
		return v.HTTPStatus >= 100 && !(v.HTTPStatus >= 200 && v.HTTPStatus <= 299) && v.HTTPStatus != 404 && v.HTTPStatus != 410 && v.HTTPStatus != 401 && v.HTTPStatus != 403 && v.HTTPStatus != 407 && v.HTTPStatus != 451 && v.HTTPStatus != 429 && v.HTTPStatus < 500
	case "blocked", "redirect_limit", "timeout", "network_error", "tls_error", "cancelled":
		return true
	default:
		return false
	}
}

// Structural validation prevents a bad checker from reflecting credentials,
// paths or diagnostics. DNS/public-address admission belongs to the transport;
// this step deliberately performs no second network lookup.
func safeResourceOrigin(value string) bool {
	if len(value) > types.CareerRoadmapMaxURLBytes || strings.ContainsFunc(value, unicode.IsControl) || strings.ContainsRune(value, '#') {
		return false
	}
	u, e := url.Parse(value)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawPath != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" || u.Port() != "" && u.Port() != "443" || len(u.Hostname()) > 253 || strings.Contains(u.Hostname(), "%") {
		return false
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil && !utils.IsPublicIP(ip) {
		return false
	}
	return true
}
