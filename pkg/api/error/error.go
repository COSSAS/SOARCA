package error

import (
	"errors"
	"net/http"

	"soarca/pkg/models/api"
	"soarca/pkg/models/cacao"
	"soarca/pkg/models/validator"

	"github.com/gin-gonic/gin"
)

func SendErrorResponse(g *gin.Context,
	status int,
	message string,
	orginal_call string,
	downstream string) {
	g.JSON(status, api.Error{
		Status:         status,
		Message:        message,
		OriginalCall:   orginal_call,
		DownstreamCall: downstream,
	})
}

// SendValidationErrorResponse answers a call that was refused with err by
// decoder.ValidatePlaybook, Playbook.Validate or Variables.Validate.
func SendValidationErrorResponse(g *gin.Context, err error, originalCall string) {
	var invalid *cacao.ValidationError
	switch {
	case errors.As(err, &invalid):
		details := make([]api.ErrorDetail, len(invalid.Violations))
		for index, violation := range invalid.Violations {
			details[index] = api.ErrorDetail(violation)
		}
		g.JSON(http.StatusUnprocessableEntity, api.Error{
			Status:       http.StatusUnprocessableEntity,
			Message:      "Validation failed",
			OriginalCall: originalCall,
			Details:      details,
		})
	case errors.Is(err, validator.ErrInvalidJson):
		SendErrorResponse(g, http.StatusBadRequest, "Playbook is not valid JSON", originalCall, err.Error())
	default:
		SendErrorResponse(g, http.StatusInternalServerError, "Could not validate playbook", originalCall, err.Error())
	}
}
