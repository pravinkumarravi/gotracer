package apiv1

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/db"
	"go.laravel.com/redis"
	"go.laravel.com/web"

	"app/authhttp"
	"app/internal/tracking/commands"
	"app/models"
	"app/repositories"
)

func ListCommands(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	items, err := repositories.NewCommandRepo(db.From(r).Pool()).ListByOrg(r, p.OrgID, 100)
	if err != nil {
		return authhttp.ErrorFromService(r, err)
	}
	if items == nil {
		items = []models.Command{}
	}
	return web.JSON(map[string]any{"data": items})
}

func SendCommand(r *web.Request) *web.Response {
	p, _ := authhttp.PrincipalFrom(r)
	var in struct {
		DeviceID    string         `json:"device_id"`
		Type        string         `json:"type"`
		TextChannel bool           `json:"text_channel"`
		Payload     map[string]any `json:"payload"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		return authhttp.JSONError(r, http.StatusBadRequest, "invalid_json", "Invalid JSON payload.", nil)
	}
	devID, err := uuid.Parse(strings.TrimSpace(in.DeviceID))
	if err != nil {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "invalid_device_id", "Valid device_id UUID is required.", nil)
	}
	if resp := checkDeviceAccess(r, p, devID); resp != nil {
		return resp
	}
	cmdType := strings.TrimSpace(in.Type)
	if cmdType == "" {
		return authhttp.JSONError(r, http.StatusUnprocessableEntity, "validation_error", "Command type is required.", nil)
	}

	payloadJSON, _ := json.Marshal(in.Payload)
	if len(in.Payload) == 0 {
		payloadJSON = []byte("{}")
	}
	expires := time.Now().UTC().Add(2 * time.Minute)
	userID := p.UserID
	cmd := &models.Command{
		OrganizationID: p.OrgID,
		DeviceID:       devID,
		CreatedBy:      &userID,
		Type:           cmdType,
		TextChannel:    in.TextChannel,
		Payload:        payloadJSON,
		Status:         "queued",
		ExpiresAt:      &expires,
	}
	pool := db.From(r).Pool()
	if err := repositories.NewCommandRepo(pool).Create(r, cmd); err != nil {
		return authhttp.ErrorFromService(r, err)
	}

	var protoHint string
	_ = pool.QueryRowContext(r, `SELECT protocol_hint FROM devices WHERE organization_id = $1 AND id = $2`, p.OrgID, devID).Scan(&protoHint)
	if protoHint == "" || protoHint == "auto" {
		protoHint = "gt06"
	}

	// Relay over Redis Pub/Sub so APP_ROLE=ingest dispatches to the active device session.
	disp := commands.NewDispatcher(nil, repositories.NewCommandRepo(pool), nil, redis.From(r), nil)
	_ = disp.PublishRelay(r, commands.Command{
		ID:             cmd.ID,
		OrganizationID: cmd.OrganizationID,
		DeviceID:       cmd.DeviceID,
		Type:           cmd.Type,
		TextChannel:    cmd.TextChannel,
		Payload:        in.Payload,
		Protocol:       protoHint,
		ExpiresAt:      cmd.ExpiresAt,
	})

	resp := web.JSON(cmd)
	resp.Status = http.StatusCreated
	return resp
}
