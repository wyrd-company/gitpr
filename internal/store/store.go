package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/wyrd-company/gitpr/internal/gitutil"
	"github.com/wyrd-company/gitpr/internal/model"
)

const (
	configRefPrefix   = "refs/gitpr/config"
	prRefPrefix       = "refs/gitpr/pr"
	indexRefPrefix    = "refs/gitpr/index"
	openPairRefPrefix = "refs/gitpr/openpair"
	prFileName        = "pr.yaml"
	configFileName    = "config.yaml"
	zeroOID           = "0000000000000000000000000000000000000000"
)

type Store struct {
	repo           *gitutil.Repo
	beforeSaveHook func()
}

var ErrMetadataConflict = errors.New("gitpr metadata changed concurrently")
var ErrLegacyRecord = errors.New("gitpr record is a legacy snapshot")
var ErrSchema2WriteSchema = errors.New("schema-2 write requires a schema-2 record")
var ErrUnsupportedSchema = errors.New("unsupported PR schema")
var ErrDuplicateEventID = errors.New("duplicate review event ID")
var ErrInvalidEventObjectID = errors.New("review event has an invalid object ID")
var ErrOpenPairConflict = errors.New("an open branch-based PR already tracks this branch pair")
var ErrMergeConflict = errors.New("branch-based merge transaction conflicted")
var ErrMergedStateRequiresMerge = errors.New("merged state requires the atomic branch merge operation")
var ErrTerminalStateTransition = errors.New("terminal branch-based PR state cannot transition")
var ErrTerminalProvenanceMutation = errors.New("terminal branch-based PR provenance is immutable")

func New(root string) (*Store, error) {
	repo, err := gitutil.Open(root)
	if err != nil {
		return nil, err
	}
	return &Store{repo: repo}, nil
}

// NewAllowBare opens a store from either a worktree or a bare Git directory.
func NewAllowBare(root string) (*Store, error) {
	repo, err := gitutil.OpenAllowBare(root)
	if err != nil {
		return nil, err
	}
	return &Store{repo: repo}, nil
}

// RecordRevision captures one committed snapshot along refs/gitpr/pr/<id>/meta.
type RecordRevision struct {
	CommitSHA string
	Timestamp time.Time
	PR        model.PR2
}

func (s *Store) LoadConfig() (model.Config, error) {
	data, err := s.showFileFromRef(configRefPrefix+"/meta", configFileName)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return model.Config{}, nil
		}
		return model.Config{}, err
	}

	var cfg model.Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return model.Config{}, err
	}
	return cfg, nil
}

func (s *Store) SaveConfig(cfg model.Config) error {
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}

	metaRef := configRefPrefix + "/meta"
	oldMeta, _ := s.resolveRef(metaRef)
	commit, err := s.writeCommit(configFileName, data, oldMeta, "gitpr: update config")
	if err != nil {
		return err
	}

	return s.batchUpdateRefs([]refUpdate{
		{
			Action: "update",
			Ref:    metaRef,
			NewOID: commit,
			OldOID: oidOrZero(oldMeta),
		},
	})
}

func (s *Store) SavePR2(pr model.PR2, previousState model.PRState, expectedMeta string) (string, error) {
	return s.savePR2(pr, previousState, expectedMeta, nil)
}

func (s *Store) MergePR2(pr model.PR2, expectedMeta string) (string, error) {
	if pr.BaseTag != nil {
		return "", errors.New("cannot merge into an immutable tag; close with integrated evidence")
	}
	if pr.State != model.PRStateMerged || len(pr.Events) == 0 {
		return "", errors.New("merged schema-2 PR requires a review event")
	}
	data, err := s.showFileFromRef(expectedMeta, prFileName)
	if err != nil {
		return "", err
	}
	var previous model.PR2
	if err := yaml.Unmarshal(data, &previous); err != nil {
		return "", err
	}
	latest := pr.Events[len(pr.Events)-1]
	baseUpdate := &refUpdate{Action: "update", Ref: "refs/heads/" + pr.BaseBranch, NewOID: latest.SourceHeadSHA, OldOID: latest.BaseHeadSHA}
	return s.savePR2(pr, previous.State, expectedMeta, baseUpdate)
}

func (s *Store) savePR2(pr model.PR2, previousState model.PRState, expectedMeta string, baseUpdate *refUpdate) (string, error) {
	if strings.TrimSpace(pr.ID) == "" {
		return "", errors.New("PR ID is required")
	}
	if pr.Schema != 2 {
		return "", errors.New("schema-2 PR must have schema: 2")
	}
	var previous *model.PR2
	if expectedMeta != "" {
		data, err := s.showFileFromRef(expectedMeta, prFileName)
		if err != nil {
			return "", err
		}
		var loaded model.PR2
		if yaml.Unmarshal(data, &loaded) == nil && loaded.Schema == 2 {
			previous = &loaded
			previousState = loaded.State
		}
	}
	if previous != nil {
		if !reflect.DeepEqual(previous.BaseTag, pr.BaseTag) {
			return "", errors.New("base tag identity is immutable")
		}
		if isTerminalState(previous.State) && pr.State != previous.State {
			return "", fmt.Errorf("%w: PR %s is %s and cannot become %s", ErrTerminalStateTransition, pr.ID, previous.State, pr.State)
		}
		if previous.State == model.PRStateMerged && pr.State == model.PRStateMerged &&
			(!equalTimePtr(previous.MergedAt, pr.MergedAt) || previous.MergedEventID != pr.MergedEventID || !reflect.DeepEqual(previous.Closure, pr.Closure)) {
			return "", fmt.Errorf("%w for merged PR %s", ErrTerminalProvenanceMutation, pr.ID)
		}
		if previous.State == model.PRStateClosed && pr.State == model.PRStateClosed &&
			(!equalTimePtr(previous.ClosedAt, pr.ClosedAt) || !reflect.DeepEqual(previous.Closure, pr.Closure)) {
			return "", fmt.Errorf("%w for closed PR %s", ErrTerminalProvenanceMutation, pr.ID)
		}
	}
	if pr.State == model.PRStateMerged && baseUpdate == nil {
		if previous == nil || previous.State != model.PRStateMerged {
			return "", fmt.Errorf("%w for PR %s", ErrMergedStateRequiresMerge, pr.ID)
		}
	}
	if s.beforeSaveHook != nil {
		s.beforeSaveHook()
	}
	if err := s.validateEventHistory(pr, expectedMeta); err != nil {
		return "", err
	}

	data, err := yaml.Marshal(pr)
	if err != nil {
		return "", err
	}
	message := "gitpr: update " + pr.ID
	if expectedMeta == "" {
		message = "gitpr: create " + pr.ID
	}
	metaCommit, err := s.writeCommit(prFileName, data, expectedMeta, message)
	if err != nil {
		return "", err
	}

	metaRef := s.metaRef(pr.ID)
	currentIndexRef := s.indexRef2(pr.State, pr.ID)
	oldCurrentIndex, _ := s.resolveRef(currentIndexRef)
	updates := make([]refUpdate, 0, 8)
	if pr.BaseTag != nil {
		tag := pr.BaseTag
		if !strings.HasPrefix(tag.Ref, "refs/tags/") || strings.ContainsAny(tag.Ref, " \t\r\n") || !isFullObjectID(tag.ObjectSHA) || !isFullObjectID(tag.CommitSHA) || pr.BaseBranch != tag.Ref {
			return "", errors.New("invalid immutable tag identity")
		}
		// Check the tag in the same ref transaction as creation or a verdict append.
		// Metadata-only edits and closure remain possible after tag loss.
		if previous == nil || len(pr.Events) > len(previous.Events) {
			updates = append(updates, refUpdate{Action: "verify", Ref: tag.Ref, OldOID: tag.ObjectSHA})
		}
	}
	if baseUpdate != nil {
		updates = append(updates, *baseUpdate)
	}
	updates = append(updates, refUpdate{Action: "update", Ref: metaRef, NewOID: metaCommit, OldOID: oidOrZero(expectedMeta)}, refUpdate{
		Action: "update", Ref: currentIndexRef, NewOID: metaCommit, OldOID: oidOrZero(oldCurrentIndex),
	})
	openPairRef := s.openPairRef(pr.SourceBranch, pr.BaseBranch)
	if expectedMeta == "" && pr.State == model.PRStateOpen {
		updates = append(updates, refUpdate{Action: "update", Ref: openPairRef, NewOID: metaCommit, OldOID: zeroOID})
	}
	if previousState == model.PRStateOpen && pr.State != model.PRStateOpen {
		if oid, err := s.resolveRef(openPairRef); err == nil {
			updates = append(updates, refUpdate{Action: "delete", Ref: openPairRef, OldOID: oid})
		}
	}
	if previousState != "" && previousState != pr.State {
		oldRef := s.indexRef2(previousState, pr.ID)
		if oid, err := s.resolveRef(oldRef); err == nil {
			updates = append(updates, refUpdate{Action: "delete", Ref: oldRef, OldOID: oid})
		}
	}

	pins := s.desiredPR2Pins(pr)
	existing, err := s.listRefs(prRefPrefix + "/" + pr.ID + "/events")
	if err != nil {
		return "", err
	}
	anchors, err := s.listRefs(prRefPrefix + "/" + pr.ID + "/anchors")
	if err != nil {
		return "", err
	}
	existing = append(existing, anchors...)
	tags, err := s.listRefs(prRefPrefix + "/" + pr.ID + "/tag")
	if err != nil {
		return "", err
	}
	existing = append(existing, tags...)
	for _, ref := range existing {
		desired, keep := pins[ref.Name]
		if !keep {
			updates = append(updates, refUpdate{Action: "delete", Ref: ref.Name, OldOID: ref.Oid})
			continue
		}
		delete(pins, ref.Name)
		if desired != ref.Oid {
			updates = append(updates, refUpdate{Action: "update", Ref: ref.Name, NewOID: desired, OldOID: ref.Oid})
		}
	}
	for ref, oid := range pins {
		updates = append(updates, refUpdate{Action: "update", Ref: ref, NewOID: oid, OldOID: zeroOID})
	}

	if err := s.batchUpdateRefs(updates); err != nil {
		if isRefConflict(err) {
			if baseUpdate != nil {
				return "", fmt.Errorf("%w for PR %s", ErrMergeConflict, pr.ID)
			}
			if expectedMeta == "" && pr.State == model.PRStateOpen {
				return "", fmt.Errorf("%w: %s into %s", ErrOpenPairConflict, pr.SourceBranch, pr.BaseBranch)
			}
			return "", fmt.Errorf("%w for PR %s", ErrMetadataConflict, pr.ID)
		}
		return "", err
	}
	return metaRef, nil
}

func isTerminalState(state model.PRState) bool {
	return state == model.PRStateMerged || state == model.PRStateClosed
}

func equalTimePtr(left, right *time.Time) bool {
	if left == nil || right == nil {
		return left == right
	}
	return left.Equal(*right)
}

func (s *Store) DeletePR2(pr model.PR2, expectedMeta string) error {
	updates := []refUpdate{{Action: "delete", Ref: s.metaRef(pr.ID), OldOID: expectedMeta}}
	if oid, err := s.resolveRef(s.indexRef2(pr.State, pr.ID)); err == nil {
		updates = append(updates, refUpdate{Action: "delete", Ref: s.indexRef2(pr.State, pr.ID), OldOID: oid})
	}
	if pr.State == model.PRStateOpen {
		ref := s.openPairRef(pr.SourceBranch, pr.BaseBranch)
		if oid, err := s.resolveRef(ref); err == nil {
			updates = append(updates, refUpdate{Action: "delete", Ref: ref, OldOID: oid})
		}
	}
	refs, err := s.listRefs(prRefPrefix + "/" + pr.ID)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		if ref.Name != s.metaRef(pr.ID) {
			updates = append(updates, refUpdate{Action: "delete", Ref: ref.Name, OldOID: ref.Oid})
		}
	}
	if err := s.batchUpdateRefs(updates); err != nil {
		if isRefConflict(err) {
			return fmt.Errorf("%w for PR %s", ErrMetadataConflict, pr.ID)
		}
		return err
	}
	return nil
}

func (s *Store) validateEventHistory(pr model.PR2, expectedMeta string) error {
	seen := make(map[string]struct{}, len(pr.Events))
	for _, event := range pr.Events {
		if _, duplicate := seen[event.ID]; duplicate {
			return fmt.Errorf("%w %q", ErrDuplicateEventID, event.ID)
		}
		seen[event.ID] = struct{}{}
	}
	previousEventCount := 0
	if expectedMeta == "" {
		return validateNewEventObjectIDs(pr.Events, previousEventCount)
	}
	data, err := s.showFileFromRef(expectedMeta, prFileName)
	if err != nil {
		return err
	}
	var discriminator struct {
		Schema *int `yaml:"schema"`
	}
	if err := yaml.Unmarshal(data, &discriminator); err != nil {
		return err
	}
	if discriminator.Schema == nil || *discriminator.Schema != 2 {
		return fmt.Errorf("%w: prior metadata is not schema 2", ErrSchema2WriteSchema)
	}
	var previous model.PR2
	if err := yaml.Unmarshal(data, &previous); err != nil {
		return err
	}
	if len(pr.Events) < len(previous.Events) {
		return errors.New("review events are append-only")
	}
	previousEventCount = len(previous.Events)
	for i := range previous.Events {
		if !sameReviewEvent(pr.Events[i], previous.Events[i]) {
			return errors.New("review events are immutable")
		}
	}
	return validateNewEventObjectIDs(pr.Events, previousEventCount)
}

func validateNewEventObjectIDs(events []model.ReviewEvent, start int) error {
	for _, event := range events[start:] {
		for field, value := range map[string]string{
			"source_head_sha": event.SourceHeadSHA,
			"base_head_sha":   event.BaseHeadSHA,
			"merge_base_sha":  event.MergeBaseSHA,
		} {
			if !isFullObjectID(value) {
				return fmt.Errorf("%w: event %q field %s must be 40 lowercase hexadecimal characters", ErrInvalidEventObjectID, event.ID, field)
			}
		}
	}
	return nil
}

func isFullObjectID(value string) bool {
	if len(value) != 40 {
		return false
	}
	for _, char := range value {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return false
		}
	}
	return true
}

func sameReviewEvent(left, right model.ReviewEvent) bool {
	return left.ID == right.ID &&
		left.SourceHeadSHA == right.SourceHeadSHA &&
		left.BaseHeadSHA == right.BaseHeadSHA &&
		left.MergeBaseSHA == right.MergeBaseSHA &&
		left.Verdict == right.Verdict &&
		left.Timestamp.Equal(right.Timestamp) &&
		left.PredecessorEventID == right.PredecessorEventID
}

func (s *Store) desiredPR2Pins(pr model.PR2) map[string]string {
	pins := make(map[string]string)
	if pr.BaseTag != nil {
		pins[prRefPrefix+"/"+pr.ID+"/tag/object"] = pr.BaseTag.ObjectSHA
		pins[prRefPrefix+"/"+pr.ID+"/tag/commit"] = pr.BaseTag.CommitSHA
	}
	pairs := make(map[string]struct{}, len(pr.Events))
	for _, event := range pr.Events {
		prefix := fmt.Sprintf("%s/%s/events/%s", prRefPrefix, pr.ID, event.ID)
		pins[prefix+"/head"] = event.SourceHeadSHA
		pins[prefix+"/base"] = event.BaseHeadSHA
		pairs[event.SourceHeadSHA+"\x00"+event.BaseHeadSHA] = struct{}{}
	}
	for _, thread := range pr.Threads {
		if thread.Kind != model.ThreadAnchored || thread.Anchor == nil {
			continue
		}
		pair := thread.Anchor.SourceHeadSHA + "\x00" + thread.Anchor.BaseHeadSHA
		if _, recorded := pairs[pair]; recorded {
			continue
		}
		prefix := fmt.Sprintf("%s/%s/anchors/%s", prRefPrefix, pr.ID, thread.ID)
		pins[prefix+"/head"] = thread.Anchor.SourceHeadSHA
		pins[prefix+"/base"] = thread.Anchor.BaseHeadSHA
	}
	return pins
}

func (s *Store) loadRecordData(id string) (string, []byte, error) {
	resolvedID, err := s.resolvePRID(id)
	if err != nil {
		return "", nil, err
	}

	metaRef := s.metaRef(resolvedID)
	metaVersion, exists, err := s.resolveRefForLoad(metaRef)
	if err != nil {
		return "", nil, err
	}
	if !exists {
		return "", nil, fmt.Errorf("PR %q not found", id)
	}
	data, err := s.showFileFromRef(metaVersion, prFileName)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil, fmt.Errorf("PR %q not found", id)
		}
		return "", nil, err
	}
	return metaVersion, data, nil
}

func (s *Store) LoadPR(id string) (model.PR2, string, error) {
	metaVersion, data, err := s.loadRecordData(id)
	if err != nil {
		return model.PR2{}, "", err
	}

	var discriminator struct {
		Schema *int `yaml:"schema"`
	}
	if err := yaml.Unmarshal(data, &discriminator); err != nil {
		return model.PR2{}, "", err
	}
	if discriminator.Schema == nil {
		return model.PR2{}, "", fmt.Errorf("%w: %s", ErrLegacyRecord, legacyRecordGuidance(id))
	}
	if *discriminator.Schema != 2 {
		return model.PR2{}, "", fmt.Errorf("%w %d", ErrUnsupportedSchema, *discriminator.Schema)
	}
	var pr model.PR2
	if err := yaml.Unmarshal(data, &pr); err != nil {
		return model.PR2{}, "", err
	}
	return pr, metaVersion, nil
}

// LoadPRHistory returns the chronological schema-2 metadata snapshots for a PR
// from oldest commit to the current tip of refs/gitpr/pr/<id>/meta.
func (s *Store) LoadPRHistory(id string) ([]RecordRevision, error) {
	_, metaVersion, err := s.LoadPR(id)
	if err != nil {
		return nil, err
	}
	return s.LoadPRHistoryAt(metaVersion)
}

// LoadPRHistoryAt returns the chronological schema-2 metadata snapshots from
// the oldest commit up to the exact metadata commit SHA, ensuring snapshot
// consistency when refs move concurrently.
func (s *Store) LoadPRHistoryAt(metaCommit string) ([]RecordRevision, error) {
	metaCommit = strings.TrimSpace(metaCommit)
	if metaCommit == "" {
		return nil, errors.New("metadata commit SHA is required")
	}

	out, err := runGit(context.Background(), s.repo.CommonRoot, "log", "--reverse", "--format=%H%x09%cI", metaCommit)
	if err != nil {
		return nil, err
	}

	lines := splitLines(out)
	revisions := make([]RecordRevision, 0, len(lines))
	for _, line := range lines {
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) != 2 {
			continue
		}
		commitSHA := strings.TrimSpace(parts[0])
		commitTime, _ := time.Parse(time.RFC3339, strings.TrimSpace(parts[1]))

		data, err := s.showFileFromRef(commitSHA, prFileName)
		if err != nil {
			return nil, err
		}
		var discriminator struct {
			Schema *int `yaml:"schema"`
		}
		if err := yaml.Unmarshal(data, &discriminator); err != nil {
			return nil, err
		}
		if discriminator.Schema == nil || *discriminator.Schema != 2 {
			continue
		}
		var pr model.PR2
		if err := yaml.Unmarshal(data, &pr); err != nil {
			return nil, err
		}
		revisions = append(revisions, RecordRevision{
			CommitSHA: commitSHA,
			Timestamp: commitTime.UTC(),
			PR:        pr,
		})
	}
	return revisions, nil
}

// legacyRecordGuidance names the documented raw-git retrieval and removal path
// for a schema-absent record. gitpr no longer reads or mutates those records,
// so this text is the only discovery path for a holder of one.
func legacyRecordGuidance(id string) string {
	return fmt.Sprintf(
		"PR %q predates the branch-based model and gitpr no longer reads it. "+
			"Read it with `git show refs/gitpr/pr/%[1]s/meta:pr.yaml`, "+
			"recreate the review with `gitpr create`, then remove the record with "+
			"`git for-each-ref --format='%%(refname)' refs/gitpr/pr/%[1]s 'refs/gitpr/index/*/%[1]s' | "+
			"while read -r ref; do git update-ref -d \"$ref\"; done` (irreversible). "+
			"The \"Legacy records\" section of docs/user/usage.md at "+
			"https://github.com/wyrd-company/gitpr carries the full story.",
		id,
	)
}

func (s *Store) ListPRs(filter string) ([]model.PR2, int, error) {
	filter = strings.ToLower(strings.TrimSpace(filter))
	if filter == "" {
		filter = string(model.PRStateOpen)
	}

	ids, err := s.listIDsForFilter(filter)
	if err != nil {
		return nil, 0, err
	}

	prs := make([]model.PR2, 0, len(ids))
	skipped := 0
	for _, id := range ids {
		pr, _, err := s.LoadPR(id)
		if err != nil {
			if errors.Is(err, ErrUnsupportedSchema) || errors.Is(err, ErrLegacyRecord) {
				skipped++
				continue
			}
			return nil, 0, err
		}
		prs = append(prs, pr)
	}

	sort.Slice(prs, func(i, j int) bool {
		return prs[i].ID < prs[j].ID
	})
	return prs, skipped, nil
}

func (s *Store) ExportPR(id, targetDir string) error {
	resolvedID, err := s.resolvePRID(id)
	if err != nil {
		return err
	}
	// Export reads the record, so it dispatches on schema like every other
	// id verb: a legacy or unsupported record is refused, never written out.
	if _, _, err := s.LoadPR(resolvedID); err != nil {
		return err
	}

	resolvedRef, err := s.resolveRef(s.metaRef(resolvedID))
	if err != nil {
		return err
	}

	absTarget, err := filepath.Abs(targetDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(absTarget, 0o755); err != nil {
		return err
	}

	cmdArchive := exec.Command("git", "-C", s.repo.CommonRoot, "archive", "--format=tar", resolvedRef)
	cmdExtract := exec.Command("tar", "-x", "-C", absTarget)

	reader, writer := io.Pipe()
	cmdArchive.Stdout = writer
	cmdExtract.Stdin = reader

	var archiveStderr bytes.Buffer
	var extractStderr bytes.Buffer
	cmdArchive.Stderr = &archiveStderr
	cmdExtract.Stderr = &extractStderr

	if err := cmdExtract.Start(); err != nil {
		_ = reader.Close()
		_ = writer.Close()
		return err
	}
	if err := cmdArchive.Start(); err != nil {
		_ = reader.Close()
		_ = writer.Close()
		_ = cmdExtract.Wait()
		return err
	}

	archiveErr := cmdArchive.Wait()
	_ = writer.Close()
	extractErr := cmdExtract.Wait()
	_ = reader.Close()

	if archiveErr != nil {
		return fmt.Errorf("git archive: %s: %w", strings.TrimSpace(archiveStderr.String()), archiveErr)
	}
	if extractErr != nil {
		return fmt.Errorf("tar extract: %s: %w", strings.TrimSpace(extractStderr.String()), extractErr)
	}

	return nil
}

func (s *Store) resolvePRID(id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", errors.New("PR ID is required")
	}

	if _, err := s.resolveRef(s.metaRef(id)); err == nil {
		return id, nil
	}

	refs, err := s.listRefs(prRefPrefix + "/" + id + "*/meta")
	if err != nil {
		return "", err
	}

	ids := make([]string, 0, len(refs))
	for _, ref := range refs {
		ids = append(ids, prIDFromMetaRef(ref.Name))
	}

	switch len(ids) {
	case 0:
		return "", fmt.Errorf("PR %q not found", id)
	case 1:
		return ids[0], nil
	default:
		return "", fmt.Errorf("PR ID prefix %q is ambiguous", id)
	}
}

func (s *Store) listIDsForFilter(filter string) ([]string, error) {
	refNames := map[string]struct{}{}

	addRefs := func(pattern string) error {
		refs, err := s.listRefs(pattern)
		if err != nil {
			return err
		}
		for _, ref := range refs {
			refNames[ref.Name] = struct{}{}
		}
		return nil
	}

	switch filter {
	case "all":
		if err := addRefs(prRefPrefix + "/*/meta"); err != nil {
			return nil, err
		}
	case "open", "merged", "closed":
		if err := addRefs(indexRefPrefix + "/" + filter + "/*"); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unsupported status filter %q", filter)
	}

	ids := make([]string, 0, len(refNames))
	for ref := range refNames {
		ids = append(ids, prIDFromAnyRef(ref))
	}
	sort.Strings(ids)
	return ids, nil
}

type gitRef struct {
	Name string
	Oid  string
}

func (s *Store) listRefs(pattern string) ([]gitRef, error) {
	out, err := runGit(context.Background(), s.repo.CommonRoot, "for-each-ref", "--format=%(refname)%09%(objectname)", pattern)
	if err != nil {
		return nil, err
	}

	lines := splitLines(out)
	refs := make([]gitRef, 0, len(lines))
	for _, line := range lines {
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) != 2 {
			continue
		}
		refs = append(refs, gitRef{Name: parts[0], Oid: parts[1]})
	}
	return refs, nil
}

func (s *Store) resolveRef(ref string) (string, error) {
	out, err := runGit(context.Background(), s.repo.CommonRoot, "rev-parse", "--verify", ref)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

func (s *Store) resolveRefForLoad(ref string) (string, bool, error) {
	out, err := runGit(context.Background(), s.repo.CommonRoot, "rev-parse", "--verify", "--quiet", ref)
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return strings.TrimSpace(out), true, nil
}

func (s *Store) showFileFromRef(ref, fileName string) ([]byte, error) {
	out, err := runGit(context.Background(), s.repo.CommonRoot, "show", ref+":"+fileName)
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "invalid object name") || strings.Contains(msg, "does not exist") || strings.Contains(msg, "exists on disk, but not in") {
			return nil, os.ErrNotExist
		}
		return nil, err
	}
	return []byte(out), nil
}

func (s *Store) writeCommit(fileName string, data []byte, parent, message string) (string, error) {
	blob, err := hashObject(s.repo.CommonRoot, data)
	if err != nil {
		return "", err
	}

	treeInput := fmt.Sprintf("100644 blob %s\t%s\n", blob, fileName)
	tree, err := runGitWithStdin(context.Background(), s.repo.CommonRoot, treeInput, "mktree")
	if err != nil {
		return "", err
	}
	tree = strings.TrimSpace(tree)

	args := []string{"commit-tree", tree, "-m", message}
	if parent != "" {
		args = append(args, "-p", parent)
	}

	env, err := commitEnv(s.repo.CommonRoot)
	if err != nil {
		return "", err
	}

	commit, err := runGitWithEnv(context.Background(), s.repo.CommonRoot, env, "", args...)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(commit), nil
}

func (s *Store) metaRef(id string) string {
	return prRefPrefix + "/" + id + "/meta"
}

func (s *Store) indexRef2(state model.PRState, id string) string {
	return indexRefPrefix + "/" + string(state) + "/" + id
}

func (s *Store) openPairRef(sourceBranch, baseBranch string) string {
	digest := sha256.Sum256([]byte(sourceBranch + "\x00" + baseBranch))
	return fmt.Sprintf("%s/%x", openPairRefPrefix, digest)
}

func prIDFromMetaRef(ref string) string {
	ref = strings.TrimPrefix(ref, prRefPrefix+"/")
	return strings.TrimSuffix(ref, "/meta")
}

func prIDFromAnyRef(ref string) string {
	if strings.HasPrefix(ref, prRefPrefix+"/") {
		return prIDFromMetaRef(ref)
	}
	parts := strings.Split(ref, "/")
	return parts[len(parts)-1]
}

func hashObject(dir string, data []byte) (string, error) {
	out, err := runGitWithStdin(context.Background(), dir, string(data), "hash-object", "-w", "--stdin")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	return runGitWithEnv(ctx, dir, stableGitEnv(), "", args...)
}

func runGitWithEnv(ctx context.Context, dir string, env []string, stdin string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = env
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		return "", fmt.Errorf("%s: %w", strings.TrimSpace(stderr.String()), err)
	}
	return stdout.String(), nil
}

func runGitWithStdin(ctx context.Context, dir, stdin string, args ...string) (string, error) {
	return runGitWithEnv(ctx, dir, stableGitEnv(), stdin, args...)
}

func stableGitEnv() []string {
	env := make([]string, 0, len(os.Environ())+1)
	for _, value := range os.Environ() {
		if !strings.HasPrefix(value, "LC_ALL=") {
			env = append(env, value)
		}
	}
	return append(env, "LC_ALL=C")
}

func splitLines(raw string) []string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(raw, "\n")
	var out []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		out = append(out, line)
	}
	return out
}

type refUpdate struct {
	Action string
	Ref    string
	NewOID string
	OldOID string
}

func (s *Store) batchUpdateRefs(updates []refUpdate) error {
	if len(updates) == 0 {
		return nil
	}

	var script strings.Builder
	script.WriteString("start\n")
	for _, update := range updates {
		switch update.Action {
		case "update":
			script.WriteString(fmt.Sprintf("update %s %s %s\n", update.Ref, update.NewOID, oidOrZero(update.OldOID)))
		case "verify":
			script.WriteString(fmt.Sprintf("verify %s %s\n", update.Ref, update.OldOID))
		case "delete":
			script.WriteString(fmt.Sprintf("delete %s %s\n", update.Ref, oidOrZero(update.OldOID)))
		default:
			return fmt.Errorf("unsupported ref update action %q", update.Action)
		}
	}
	script.WriteString("prepare\ncommit\n")

	_, err := runGitWithStdin(context.Background(), s.repo.CommonRoot, script.String(), "update-ref", "--stdin")
	return err
}

func oidOrZero(oid string) string {
	if strings.TrimSpace(oid) == "" {
		return zeroOID
	}
	return oid
}

func isRefConflict(err error) bool {
	message := err.Error()
	return strings.Contains(message, "cannot lock ref") ||
		strings.Contains(message, "reference already exists")
}

func commitEnv(dir string) ([]string, error) {
	name, _ := runGit(context.Background(), dir, "config", "user.name")
	email, _ := runGit(context.Background(), dir, "config", "user.email")

	name = strings.TrimSpace(name)
	email = strings.TrimSpace(email)
	if name == "" {
		name = "gitpr"
	}
	if email == "" {
		email = "gitpr@local"
	}

	env := os.Environ()
	env = append(env,
		"GIT_AUTHOR_NAME="+name,
		"GIT_AUTHOR_EMAIL="+email,
		"GIT_COMMITTER_NAME="+name,
		"GIT_COMMITTER_EMAIL="+email,
	)
	return env, nil
}
