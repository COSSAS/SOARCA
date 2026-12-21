package api

type Error struct {
	Status         int           `json:"status" validate:"required" example:"400"`
	Message        string        `json:"message" validate:"required" example:"missing argument in call"`
	OriginalCall   string        `json:"original-call" validate:"required" example:"/example/route"`
	DownstreamCall string        `json:"downstream-call" validate:"omitempty" example:"{\"some\" : \"json\"}"`
	Details        []ErrorDetail `json:"details,omitempty" validate:"omitempty"` // What is wrong with the request, one entry per problem
}

type ErrorDetail struct {
	Path    string `json:"path,omitempty" validate:"omitempty" example:"/workflow_start"` // JSON pointer to the property that is wrong, empty for the whole request
	Message string `json:"message" validate:"required" example:"step does not exist"`
}
