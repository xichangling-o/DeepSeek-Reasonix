package installsource

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// planRemoteZipSkill plans the single skill an https archive carries (the
// SkillHub and ClawHub download shape). The unpacked tree stays alive for the
// apply phase through the action's cleanup; the archive is fetched once.
func (t *Tool) planRemoteZipSkill(ctx context.Context, req request) ([]action, []string, error) {
	if req.Mode == "link" {
		return nil, nil, newErr(ErrUnsupportedKind, "a skill archive cannot be linked; install it with copy mode")
	}
	archive, archiveCleanup, err := t.fetchZipArchive(ctx, req.Source)
	if err != nil {
		return nil, nil, err
	}
	actions, warnings, err := t.planZipSkill(req, archive, req.Source)
	if err != nil {
		archiveCleanup()
		return nil, warnings, err
	}
	unpackCleanup := actions[0].cleanup
	actions[0].cleanup = func() {
		if unpackCleanup != nil {
			unpackCleanup()
		}
		archiveCleanup()
	}
	return actions, warnings, nil
}

// planZipSkill unpacks one archive and plans its single SKILL.md skill. The
// archive's source URL stays the action's Source so the plan names what the
// person asked for, while the temporary tree serves apply.
func (t *Tool) planZipSkill(req request, path, source string) ([]action, []string, error) {
	root, cleanup, err := unpackPluginZip(path)
	if err != nil {
		return nil, nil, err
	}
	info, err := os.Stat(root)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	// Third-party archives vary in frontmatter: fall back to the archive's slug
	// for the skill name and do not require a description before installing.
	if strings.TrimSpace(req.Name) == "" {
		req.Name = archiveSkillName(source)
	}
	strict := false
	req.Strict = &strict
	actions, err := t.localSkillActions(req, root, info)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	if len(actions) != 1 {
		cleanup()
		return nil, nil, newErr(ErrManifestMissing, "skill archive must contain exactly one SKILL.md skill; found %d", len(actions))
	}
	act := actions[0]
	if !act.skill.IsDir || act.Action != "copy_skill" {
		cleanup()
		return nil, nil, newErr(ErrUnsupportedKind, "skill archive must contain a directory skill installed in copy mode")
	}
	digest, err := copiedPluginDigest(act.skill.SourcePath)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	act.Source = source
	act.resolvedSource = ""
	act.treeDigest = digest
	act.RiskLevel = RiskMedium
	act.RiskReasons = []string{"copies a skill unpacked from a remote archive"}
	act.cleanup = cleanup
	return []action{act}, nil, nil
}

// skillArchiveURL recognizes a skill archive source without fetching: an https
// .zip URL, or a marketplace download endpoint (?slug=) used by SkillHub and
// ClawHub. Anything else keeps the ordinary direct-markdown error path.
func skillArchiveURL(raw string) bool {
	if remoteZipURL(raw) {
		return true
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return false
	}
	if strings.TrimSuffix(u.Path, "/") != "/api/v1/download" {
		return false
	}
	return strings.TrimSpace(u.Query().Get("slug")) != ""
}

// archiveSkillName derives a fallback skill name from the archive URL: the
// market's slug query parameter, else the archive's basename.
func archiveSkillName(source string) string {
	u, err := url.Parse(source)
	if err != nil {
		return ""
	}
	if slug := strings.TrimSpace(u.Query().Get("slug")); slug != "" {
		return slug
	}
	base := strings.TrimSuffix(filepath.Base(u.Path), filepath.Ext(u.Path))
	if base == "" || base == "." || base == "/" {
		return ""
	}
	return base
}
