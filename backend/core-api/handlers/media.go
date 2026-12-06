package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"time"

	"national_security_platform/backend/core-api/internal/middleware"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// evidenceBucket is the only bucket media endpoints may read from or write to.
const evidenceBucket = "national-security-evidence"

// canAccessAlert reports whether the caller may read or attach evidence for an
// alert: the original reporter always may; dashboard operators may if their
// clearance is at least the alert's classification level.
// Operators need the alerts.read permission.
func canAccessAlert(r *http.Request, reporterID uuid.UUID, classification string) bool {
	userID, _ := r.Context().Value(middleware.UserIDKey).(string)
	clearance, _ := r.Context().Value(middleware.UserClearanceKey).(string)

	if userID != "" && userID == reporterID.String() {
		return true
	}
	if !middleware.HasPermission(r.Context(), "alerts.read") {
		return false
	}

	alertRank := middleware.ClearanceRank(classification)
	if alertRank == 0 {
		alertRank = 1
	}
	return middleware.ClearanceRank(clearance) >= alertRank
}

// lookupAlertAccess returns the reporter and classification of an alert.
func (h *Handler) lookupAlertAccess(ctx context.Context, alertID uuid.UUID) (uuid.UUID, string, error) {
	var reporterID uuid.UUID
	var classification *string
	err := h.db.QueryRow(ctx,
		`SELECT user_id, classification_level FROM alerts WHERE id = $1`, alertID,
	).Scan(&reporterID, &classification)
	if err != nil {
		return uuid.Nil, "", err
	}
	if classification == nil {
		return reporterID, "UNCLASSIFIED", nil
	}
	return reporterID, *classification, nil
}

// UploadMediaResponse represents the response after a successful upload
type UploadMediaResponse struct {
	ID          string `json:"id"`
	StoragePath string `json:"storage_path"`
	Hash        string `json:"hash_sha256"`
	MimeType    string `json:"mime_type"`
}

// HandleMediaUpload handles file uploads for evidence
func (h *Handler) HandleMediaUpload(w http.ResponseWriter, r *http.Request) {
	// Limit upload size (e.g., 50MB for video)
	err := r.ParseMultipartForm(50 << 20)
	if err != nil {
		http.Error(w, "File too large or invalid form", http.StatusBadRequest)
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "Missing file in request", http.StatusBadRequest)
		return
	}
	defer file.Close()

	alertID := r.FormValue("alert_id")
	contentType := header.Header.Get("Content-Type")

	// alert_id becomes part of the storage key and links evidence to an alert,
	// so it must be a real alert the caller is allowed to attach evidence to.
	if alertID != "" {
		parsedAlertID, err := uuid.Parse(alertID)
		if err != nil {
			http.Error(w, "Invalid alert_id", http.StatusBadRequest)
			return
		}
		reporterID, classification, err := h.lookupAlertAccess(r.Context(), parsedAlertID)
		if errors.Is(err, pgx.ErrNoRows) {
			http.Error(w, "Alert not found", http.StatusNotFound)
			return
		}
		if err != nil {
			h.logger.Printf("Failed to look up alert for upload: %v", err)
			http.Error(w, "Internal error", http.StatusInternalServerError)
			return
		}
		if !canAccessAlert(r, reporterID, classification) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		alertID = parsedAlertID.String()
	}

	// Calculate SHA-256 hash while reading to a buffer (or pipe)
	hash := sha256.New()

	// We need to read the file twice (once for hash, once for upload)
	// or use a TEE reader. Since we are uploading to S3, we can use a TeeReader
	// if we buffer it or if the S3 client supports streaming.
	// MinIO client supports io.Reader.

	pr, pw := io.Pipe()
	tee := io.TeeReader(file, pw)

	// Stream to hash and upload concurrently
	hashErrChan := make(chan error, 1)
	go func() {
		defer pw.Close()
		_, err := io.Copy(hash, tee)
		hashErrChan <- err
	}()

	// Generate storage key: uploads/alerts/{alert_id}/{random_uuid}_{filename}
	fileName := header.Filename
	ext := filepath.Ext(fileName)
	uniqueName := fmt.Sprintf("%s%s", uuid.New().String(), ext)

	storageKey := fmt.Sprintf("artifacts/%s", uniqueName)
	if alertID != "" {
		storageKey = fmt.Sprintf("alerts/%s/%s", alertID, uniqueName)
	}

	// Upload via storage provider
	_, err = h.storage.Upload(r.Context(), evidenceBucket, storageKey, pr, contentType)
	if err != nil {
		h.logger.Printf("Failed to upload to storage: %v", err)
		http.Error(w, "Failed to upload to storage", http.StatusInternalServerError)
		return
	}

	// Wait for hashing to complete
	if err := <-hashErrChan; err != nil {
		h.logger.Printf("Failed to calculate hash: %v", err)
		http.Error(w, "Internal failure during hashing", http.StatusInternalServerError)
		return
	}

	fileHash := hex.EncodeToString(hash.Sum(nil))

	// Record in database if alert_id is provided
	attachmentID := uuid.New().String()
	if alertID != "" {
		query := `
			INSERT INTO media_attachments (
				id, alert_id, storage_path, content_hash_sha256, mime_type, file_size_bytes
			) VALUES ($1, $2, $3, $4, $5, $6)
		`
		_, err = h.db.Exec(r.Context(), query,
			attachmentID, alertID, storageKey, fileHash, contentType, header.Size)

		if err != nil {
			h.logger.Printf("Failed to record attachment in DB: %v", err)
			// We don't fail the request if storage succeeded but DB failed (though we should)
		}
	}

	response := UploadMediaResponse{
		ID:          attachmentID,
		StoragePath: storageKey,
		Hash:        fileHash,
		MimeType:    contentType,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// HandleGetMediaDownloadURL generates a pre-signed URL for viewing evidence.
// Only objects linked to an alert can be accessed, and only by that alert's
// reporter or by dashboard operators cleared for the alert's classification.
func (h *Handler) HandleGetMediaDownloadURL(w http.ResponseWriter, r *http.Request) {
	if b := r.URL.Query().Get("bucket"); b != "" && b != evidenceBucket {
		http.Error(w, "Invalid bucket", http.StatusBadRequest)
		return
	}

	objectKey := r.URL.Query().Get("key")
	if objectKey == "" {
		http.Error(w, "Missing object key", http.StatusBadRequest)
		return
	}

	var reporterID uuid.UUID
	var classification *string
	err := h.db.QueryRow(r.Context(), `
		SELECT a.user_id, a.classification_level
		FROM alerts a
		WHERE a.content_media_url = $1
		   OR a.id = (SELECT ma.alert_id FROM media_attachments ma WHERE ma.storage_path = $1 LIMIT 1)
		LIMIT 1
	`, objectKey).Scan(&reporterID, &classification)
	if errors.Is(err, pgx.ErrNoRows) {
		// Unknown or unlinked objects are not served.
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	if err != nil {
		h.logger.Printf("Failed to look up media owner: %v", err)
		http.Error(w, "Internal error", http.StatusInternalServerError)
		return
	}

	level := "UNCLASSIFIED"
	if classification != nil {
		level = *classification
	}
	if !canAccessAlert(r, reporterID, level) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	url, err := h.storage.GetDownloadURL(r.Context(), evidenceBucket, objectKey, 15*time.Minute)
	if err != nil {
		h.logger.Printf("Failed to generate download URL: %v", err)
		http.Error(w, "Failed to generate access URL", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"url": url,
	})
}
