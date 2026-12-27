package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFindJPEGsIncludesDotDirectoriesAndSkipsBackups(t *testing.T) {
	root := t.TempDir()
	visible := filepath.Join(root, "photos", "visible.jpg")
	hidden := filepath.Join(root, ".test", "hidden.jpg")
	backup := filepath.Join(root, "photos", "ExifTool_Backup_20260816_120000", "backup.jpg")
	for _, file := range []string{visible, hidden, backup} {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("test"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	files, err := findSupportedFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || files[0] != hidden || files[1] != visible {
		t.Fatalf("unexpected files: %v", files)
	}
}

func TestFindJPEGsHonoursCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := findSupportedFilesWithContext(ctx, t.TempDir(), nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context cancellation, got %v", err)
	}
}

func TestReadMetadataBatchHonoursCancellationBeforeEmptyScan(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	results, failures, err := readMetadataBatchWithProgressContext(ctx, "missing-exiftool", nil, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context cancellation, got %v", err)
	}
	if results == nil || failures == nil {
		t.Fatal("cancelled metadata scan must return initialized result maps")
	}
}

func baseTestMetadata() metadata {
	return metadata{
		DateTimeOriginal:       "2025:10:01 13:39:15",
		CreateDate:             "2025:10:01 12:39:15",
		SubSecDateTimeOriginal: "2025:10:01 13:39:15.65+08:00",
		SubSecCreateDate:       "2025:10:01 12:39:15.65+08:00",
		OffsetTimeOriginal:     "+08:00",
		OffsetTimeDigitized:    "+08:00",
		CreatorTool:            "Adobe Photoshop Lightroom Classic 15.4.1 (Windows)",
		IPTCDigest:             "aaaa",
		CurrentIPTCDigest:      "aaaa",
	}
}

func TestAnalyzeInitialResidue(t *testing.T) {
	result := analyzeMetadata("test.jpg", baseTestMetadata())
	if result.State != stateInitialResidue {
		t.Fatalf("state=%v reason=%s", result.State, result.Reason)
	}
	if result.TargetLocal != "2025:10:01 13:39:15.65" || result.TargetOffset != "+09:00" || result.ShiftMinutes != 60 {
		t.Fatalf("unexpected inference: %+v", result)
	}
}

func TestAnalyzeMissingOriginalUTCOffset(t *testing.T) {
	for _, tc := range []struct {
		name, originalOffset, createOffset, original, creator string
		state                                                 analysisState
	}{
		{"Lightroom dropped UTC offset", "", "+00:00", "2026:10:07 10:11:14", "Lightroom", stateInitialResidue},
		{"Z on creation", "", "Z", "2026:10:07 10:11:14", "Lightroom", stateInitialResidue},
		{"no UTC anchor", "", "", "2026:10:07 10:11:14", "Lightroom", stateAmbiguous},
		{"nonzero creation offset", "", "+08:00", "2026:10:07 10:11:14", "Lightroom", stateAmbiguous},
		{"invalid original offset", "invalid", "+00:00", "2026:10:07 10:11:14", "Lightroom", stateAmbiguous},
		{"no source evidence", "", "+00:00", "2026:10:07 10:11:14", "", stateAmbiguous},
		{"no wall shift", "", "+00:00", "2026:10:07 07:11:14", "Lightroom", stateAmbiguous},
		{"non-minute shift", "", "+00:00", "2026:10:07 10:11:15", "Lightroom", stateAmbiguous},
		{"out of range", "", "+00:00", "2026:10:08 10:11:14", "Lightroom", stateAmbiguous},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := baseTestMetadata()
			m.DateTimeOriginal = tc.original
			m.SubSecDateTimeOriginal = tc.original + ".230"
			m.CreateDate = "2026:10:07 07:11:14"
			m.SubSecCreateDate = m.CreateDate + ".23" + tc.createOffset
			m.OffsetTimeOriginal, m.OffsetTimeDigitized = tc.originalOffset, tc.createOffset
			m.CreatorTool = tc.creator
			r := analyzePhotoMetadata("photo.jpg", m)
			if r.State != tc.state {
				t.Fatalf("unexpected classification: %+v", r)
			}
			if r.Repairable() && (r.TargetOffset != "+03:00" || r.TargetLocal != tc.original+".230" || r.SourceOffset != "+00:00") {
				t.Fatalf("must infer UTC+3 and preserve capture precision: %+v", r)
			}
		})
	}
}

func TestAnalyzeIgnoresSubsecondRoundingDifference(t *testing.T) {
	m := baseTestMetadata()
	m.SubSecDateTimeOriginal = "2025:10:01 13:39:15.809+08:00"
	m.SubSecCreateDate = "2025:10:01 12:39:15.81+08:00"
	result := analyzeMetadata("test.jpg", m)
	if result.State != stateInitialResidue {
		t.Fatalf("state=%v reason=%s", result.State, result.Reason)
	}
	if result.TargetLocal != "2025:10:01 13:39:15.809" {
		t.Fatalf("DateTimeOriginal precision was not preserved: %s", result.TargetLocal)
	}
}

func TestAnalyzeConsistent(t *testing.T) {
	m := baseTestMetadata()
	m.CreateDate = m.DateTimeOriginal
	m.SubSecCreateDate = "2025:10:01 13:39:15.65+09:00"
	m.SubSecDateTimeOriginal = "2025:10:01 13:39:15.65+09:00"
	m.OffsetTimeOriginal = "+09:00"
	m.OffsetTimeDigitized = "+09:00"
	result := analyzeMetadata("test.jpg", m)
	if result.State != stateConsistent {
		t.Fatalf("state=%v reason=%s", result.State, result.Reason)
	}
}

func TestAnalyzeCrossesMidnightFromCentralUSAToParis(t *testing.T) {
	m := baseTestMetadata()
	m.DateTimeOriginal = "2024:12:22 00:07:31"
	m.CreateDate = "2024:12:21 17:07:31"
	m.SubSecDateTimeOriginal = "2024:12:22 00:07:31.42-06:00"
	m.SubSecCreateDate = "2024:12:21 17:07:31.42-06:00"
	m.OffsetTimeOriginal = "-06:00"
	m.OffsetTimeDigitized = "-06:00"

	result := analyzeMetadata("test.jpg", m)
	if result.State != stateInitialResidue {
		t.Fatalf("state=%v reason=%s", result.State, result.Reason)
	}
	if result.TargetLocal != "2024:12:22 00:07:31.42" || result.TargetOffset != "+01:00" || result.ShiftMinutes != 420 {
		t.Fatalf("unexpected inference: %+v", result)
	}
}

func TestAnalyzeNegativeShiftFromChinaToParis(t *testing.T) {
	m := baseTestMetadata()
	m.DateTimeOriginal = "2025:01:14 12:00:42"
	m.CreateDate = "2025:01:14 19:00:42"
	m.SubSecDateTimeOriginal = "2025:01:14 12:00:42.7+08:00"
	m.SubSecCreateDate = "2025:01:14 19:00:42.7+08:00"

	result := analyzeMetadata("test.jpg", m)
	if result.State != stateInitialResidue {
		t.Fatalf("state=%v reason=%s", result.State, result.Reason)
	}
	if result.TargetLocal != "2025:01:14 12:00:42.7" || result.TargetOffset != "+01:00" || result.ShiftMinutes != -420 {
		t.Fatalf("unexpected inference: %+v", result)
	}
}

func TestInconsistentOffsetsAreAmbiguous(t *testing.T) {
	m := baseTestMetadata()
	m.OffsetTimeOriginal = "+09:00"
	m.OffsetTimeDigitized = "+08:00"

	result := analyzeMetadata("test.jpg", m)
	if result.State != stateAmbiguous || result.Repairable() {
		t.Fatalf("inconsistent offsets must be skipped: %+v", result)
	}
}

func TestAuditMarkerPreservesExistingComment(t *testing.T) {
	candidate := analyzeMetadata("photo.jpg", baseTestMetadata())
	marker := buildAuditMarker(candidate, time.Date(2026, 8, 16, 12, 44, 37, 0, time.FixedZone("CST", 8*3600)))
	if !strings.HasPrefix(marker, auditPrefix) || !strings.Contains(marker, "utc-preserved=yes") {
		t.Fatalf("bad marker: %s", marker)
	}
	combined := appendAuditMarker("existing user note", marker)
	if !strings.HasPrefix(combined, "existing user note\n") {
		t.Fatalf("existing comment was not preserved: %q", combined)
	}
	if appendAuditMarker(combined, marker) != combined {
		t.Fatal("marker was duplicated")
	}
}

func TestParseExifDate(t *testing.T) {
	parsed, err := parseExifDate("2025:10:01 13:39:15.650+09:00")
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Local != "2025:10:01 13:39:15.650" || parsed.Time.Nanosecond() != 650000000 {
		t.Fatalf("unexpected parse: %+v", parsed)
	}
}

func TestRejectMalformedCaptureDates(t *testing.T) {
	for _, value := range []string{"2025:02:29 10:00:00", "2025:01:01 24:00:00", "2025:01:01 00:00:00+14:01", "2025:01:01 00:00:00Zjunk"} {
		if _, err := parseExifDate(value); err == nil {
			t.Errorf("accepted %q", value)
		}
	}
}

func TestMixedBatchKeepsValidRecords(t *testing.T) {
	tool, err := findExifTool()
	if err != nil {
		t.Skip("ExifTool is required for integration test")
	}
	dir := t.TempDir()
	valid := filepath.Join(dir, "#旅行 01.xmp")
	wrong := filepath.Join(dir, "sidecar.jpg")
	missing := filepath.Join(dir, "missing.jpg")
	for _, path := range []string{valid, wrong} {
		if err := os.WriteFile(path, []byte(`<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description rdf:about=""/></rdf:RDF></x:xmpmeta>`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	rows, failures := readMetadataBatch(tool, []string{missing, valid, wrong})
	if len(rows) != 1 || rows[valid].FileType != "XMP" || len(failures) != 2 || failures[wrong] == nil || failures[missing] == nil {
		t.Fatalf("got %d records and failures %v", len(rows), failures)
	}
}
