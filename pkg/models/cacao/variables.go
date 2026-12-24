package cacao

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// Initialize new Variables
//
// Allows passing in multiple variables at once
func NewVariables(new ...Variable) Variables {
	variables := make(Variables)
	for _, variable := range new {
		variables.Insert(variable)
	}
	return variables
}

// Insert a variable
//
// Returns true if the variable was inserted
func (variables *Variables) Insert(new Variable) bool {
	if _, found := (*variables)[new.Name]; found {
		return false
	}
	(*variables)[new.Name] = new
	return true
}

// Insert or replace a variable
//
// Returns true if the variable was replaced
func (variables *Variables) InsertOrReplace(new Variable) bool {
	_, found := (*variables)[new.Name]
	(*variables)[new.Name] = new
	return found
}

// Insert variables map at once into the base and keep base variables in favor of source duplicates
func (variables *Variables) InsertRange(source Variables) {
	for _, variable := range source {
		variables.Insert(variable)
	}
}

// Find a variable by name
//
// Returns a Variable struct and a boolean indicating if it was found
func (variables Variables) Find(key string) (Variable, bool) {
	val, ok := variables[key]
	return val, ok
}

// Interpolate variable references into a target string
//
// Returns the Interpolated string with variables values available in the map
func (variables *Variables) Interpolate(input string) string {
	replacements := make([]string, 0)
	for key, value := range *variables {
		replacementKey := fmt.Sprint(key, ":value")
		replacements = append(replacements, replacementKey, value.Value)
	}
	return strings.NewReplacer(replacements...).Replace(input)
}

// Select a subset of variables from the map
//
// Unknown keys are ignored.
func (variables *Variables) Select(keys []string) Variables {
	newVariables := NewVariables()

	for _, key := range keys {
		if value, ok := variables.Find(key); ok {
			newVariables.InsertOrReplace(value)
		}
	}

	return newVariables
}

// Merge two maps of Cacao variables and replace the base with the source if exists
func (variables *Variables) Merge(source Variables) {
	for _, variable := range source {
		variables.InsertOrReplace(variable)
	}
}

// Validate checks that every value matches the type of its variable. It returns
// a *ValidationError when one does not.
func (variables *Variables) Validate() error {
	return NewValidationError(checkVariables(*variables))
}

// validVariableValue checks the value against the type of the variable. An empty
// value, a string, a hash without a known algorithm and an unknown type are not
// checked.
func validVariableValue(variable Variable) error {

	// All variables may be empty at the start
	if variable.Value == "" {
		return nil
	}

	switch variable.Type {
	case VariableTypeString, VariableTypeHash:
		return nil
	case VariableTypeDictionary:
		var dictionary map[string]any
		// null is valid JSON, but leaves the dictionary nil
		if err := json.Unmarshal([]byte(variable.Value), &dictionary); err != nil || dictionary == nil {
			return fmt.Errorf("value is not a valid %s", variable.Type)
		}
		return nil
	case VariableTypeHexString:
		digits, hasPrefix := strings.CutPrefix(variable.Value, "0x")
		if !hasPrefix || digits == "" || !isHex(digits) {
			return fmt.Errorf("value is not a valid %s", variable.Type)
		}
		return nil
	case VariableTypeMd5Has:
		if len(variable.Value) != 32 || !isHex(variable.Value) {
			return fmt.Errorf("value is not a valid %s", variable.Type)
		}
		return nil
	case VariableTypeSha256:
		if len(variable.Value) != 64 || !isHex(variable.Value) {
			return fmt.Errorf("value is not a valid %s", variable.Type)
		}
		return nil
	case VariableTypeBool:
		_, err := strconv.ParseBool(variable.Value)
		return wrapValue(variable.Type, err)
	case VariableTypeInt, VariableTypeLong:
		_, err := strconv.ParseInt(variable.Value, 10, 64)
		return wrapValue(variable.Type, err)
	case VariableTypeFloat:
		_, err := strconv.ParseFloat(variable.Value, 64)
		return wrapValue(variable.Type, err)
	case VariableTypeIpv4Address:
		if ip := net.ParseIP(variable.Value); ip == nil || ip.To4() == nil {
			return fmt.Errorf("value is not a valid %s", variable.Type)
		}
		return nil
	case VariableTypeIpv6Address:
		if ip := net.ParseIP(variable.Value); ip == nil || ip.To4() != nil {
			return fmt.Errorf("value is not a valid %s", variable.Type)
		}
		return nil
	case VariableTypeMacAddress:
		_, err := net.ParseMAC(variable.Value)
		return wrapValue(variable.Type, err)
	case VariableTypeUri:
		_, err := url.ParseRequestURI(variable.Value)
		return wrapValue(variable.Type, err)
	case VariableTypeUuid:
		_, err := uuid.Parse(variable.Value)
		return wrapValue(variable.Type, err)
	default:
		// Allow open vocab but no checks for that.
		return nil
	}
}

// isHex reports whether value holds whole bytes, so two hex digits for each byte.
func isHex(value string) bool {
	_, err := hex.DecodeString(value)
	return err == nil
}

func wrapValue(variableType VariableType, err error) error {
	if err != nil {
		return fmt.Errorf("value is not a valid %s", variableType)
	}
	return nil
}
