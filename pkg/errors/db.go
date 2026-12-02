package errors

import (
	"errors"
	"strings"

	"github.com/iancoleman/strcase"
	"github.com/partite-ai/modelg"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

type translatedError struct {
	error
	message string
	code    int
}

func (e *translatedError) ErrorMessage() string {
	return e.message
}

func (e *translatedError) ErrorCode() int {
	return e.code
}

func (e *translatedError) ErrorCategory() ErrorCategory {
	switch e.code {
	case 400:
		return ErrorCategoryValidation
	case 409:
		return ErrorCategoryConflict
	}
	return ErrorCategoryUnknown
}

func (e *translatedError) Unwrap() error {
	return e.error
}

func DBErrorTranslator(lookup func(tableName string) *modelg.ModelMetadata) modelg.ErrorTranslator {
	return func(err error) error {
		if uniqueErr := (*modelg.UniqueConstraintError)(nil); errors.As(err, &uniqueErr) {
			if len(uniqueErr.ConstraintColumns) == 0 {
				return &translatedError{
					error:   err,
					message: "A resource with the same unique identifier already exists.",
					code:    409,
				}
			}

			var tableName string
			displayNames := make([]string, 0, len(uniqueErr.ConstraintColumns))
			for _, col := range uniqueErr.ConstraintColumns {
				var displayName string
				if metadata := lookup(col.Table); metadata != nil {
					tableName = metadata.DisplayName
					if dn, ok := metadata.FieldDisplayNames[col.Name]; ok {
						displayName = dn
					}
				}
				if displayName == "" {
					displayName = cases.Title(language.English).String(strcase.ToDelimited(col.Name, ' '))
				}
				displayNames = append(displayNames, displayName)
			}

			if tableName == "" {
				tableName = cases.Title(language.English).String(strcase.ToDelimited(uniqueErr.ConstraintColumns[0].Table, ' '))
			}

			var message string
			if len(displayNames) == 1 {
				message = nounWithArticle(tableName) + " with the same " + displayNames[0] + " already exists."
			} else {
				message = nounWithArticle(tableName) + " with the combination of  " + strings.Join(displayNames, ", ") + " already exists."
			}

			return &translatedError{
				error:   err,
				message: message,
				code:    409,
			}
		}

		if notNullErr := (*modelg.NotNullConstraintError)(nil); errors.As(err, &notNullErr) {
			if notNullErr.ConstraintColumn == nil {
				return &translatedError{
					error:   err,
					message: "A required field is missing.",
					code:    400,
				}
			}

			var fieldName string
			if metadata := lookup(notNullErr.ConstraintColumn.Table); metadata != nil {
				fieldName = metadata.FieldDisplayNames[notNullErr.ConstraintColumn.Name]
			}

			if fieldName == "" {
				fieldName = cases.Title(language.English).String(strcase.ToDelimited(notNullErr.ConstraintColumn.Name, ' '))
			}
			return &translatedError{
				error:   err,
				message: "The " + fieldName + " field is required.",
				code:    400,
			}
		}

		if foreignKeyErr := (*modelg.ForeignKeyConstraintError)(nil); errors.As(err, &foreignKeyErr) {
			parentTableName := cases.Title(language.English).String(strcase.ToDelimited(foreignKeyErr.ParentTable, ' '))
			if metadata := lookup(foreignKeyErr.ParentTable); metadata != nil {
				parentTableName = metadata.DisplayName
			}

			childTableName := cases.Title(language.English).String(strcase.ToDelimited(foreignKeyErr.ChildTable, ' '))
			if metadata := lookup(foreignKeyErr.ChildTable); metadata != nil {
				childTableName = metadata.DisplayName
			}

			var message string
			switch foreignKeyErr.ModifiedTable {
			case "":
				message = "The resource is in use, or a referenced resource does not exist."
			case foreignKeyErr.ChildTable:
				message = "The referenced " + parentTableName + " does not exist."
			case foreignKeyErr.ParentTable:
				message = "The " + parentTableName + " is in use by a " + childTableName + "."
			default:
				message = "The resource is in use, or a referenced resource does not exist."
			}
			return &translatedError{
				error:   err,
				message: message,
				code:    409,
			}
		}

		if checkErr := (*modelg.CheckConstraintError)(nil); errors.As(err, &checkErr) {
			switch checkErr.ConstraintName {
			case "chk_self_link":
				return &translatedError{
					error:   err,
					message: "A link cannot connect an agent to itself. Please choose different agents for the source and target of the link.",
					code:    400,
				}
			case "chk_to_agent_version_not_exist":
				return &translatedError{
					error:   err,
					message: "The target agent version does not exist",
					code:    400,
				}
			case "chk_mesh_version_immutable":
				return &translatedError{
					error:   err,
					message: "A mesh version can't be changed once it is saved. Save a new version instead.",
					code:    400,
				}
			case "chk_mesh_keeps_a_version":
				return &translatedError{
					error:   err,
					message: "A mesh's only version can't be deleted. Delete the mesh instead.",
					code:    409,
				}
			case "chk_agent_keeps_a_version":
				return &translatedError{
					error:   err,
					message: "An agent's only version can't be deleted. Delete the agent instead.",
					code:    409,
				}
			case "chk_model_set_rule_match_tag_names":
				return &translatedError{
					error:   err,
					message: "A model set rule's match tags can name each tag only once.",
					code:    400,
				}
			}
			return &translatedError{
				error:   err,
				message: "The input data is not valid. Please check the documentation and data format.",
				code:    400,
			}
		}

		return err
	}
}

func nounWithArticle(noun string) string {
	if noun == "" {
		return ""
	}
	switch noun[0] {
	case 'a', 'e', 'i', 'o', 'u', 'A', 'E', 'I', 'O', 'U':
		return "An " + noun
	default:
		return "A " + noun
	}
}
