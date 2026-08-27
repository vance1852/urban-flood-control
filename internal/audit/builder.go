package audit

import (
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/vance1852/urban-flood-control/internal/domain"
	"github.com/vance1852/urban-flood-control/internal/requestctx"
)

type Builder struct {
	ActorID    *int64
	Action     string
	ObjectType string
	ObjectID   string
	Result     string
	RequestID  string
	Metadata   map[string]any
	At         time.Time
}

func FromContext(ctxPrincipal requestctx.Principal, requestID, action, objectType string, objectID int64, at time.Time) Builder {
	actorID := ctxPrincipal.UserID
	return Builder{
		ActorID:    &actorID,
		Action:     action,
		ObjectType: objectType,
		ObjectID:   strconv.FormatInt(objectID, 10),
		Result:     "success",
		RequestID:  requestID,
		Metadata:   map[string]any{},
		At:         at,
	}
}

func System(requestID, action, objectType string, objectID int64, at time.Time) Builder {
	return Builder{
		Action: action, ObjectType: objectType, ObjectID: strconv.FormatInt(objectID, 10),
		Result: "success", RequestID: requestID, Metadata: map[string]any{}, At: at,
	}
}

func (b Builder) With(key string, value any) Builder {
	copyMetadata := make(map[string]any, len(b.Metadata)+1)
	for name, current := range b.Metadata {
		copyMetadata[name] = current
	}
	copyMetadata[key] = value
	b.Metadata = copyMetadata
	return b
}

func (b Builder) Failed(reason error) Builder {
	b.Result = "failure"
	if reason != nil {
		b = b.With("error", reason.Error())
	}
	return b
}

func (b Builder) Build() (domain.AuditEvent, error) {
	metadata, err := json.Marshal(b.Metadata)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("encode audit metadata: %w", err)
	}
	return domain.AuditEvent{
		ActorID: b.ActorID, Action: b.Action, ObjectType: b.ObjectType, ObjectID: b.ObjectID,
		Result: b.Result, RequestID: b.RequestID, Metadata: metadata, CreatedAt: b.At.UTC(),
	}, nil
}
