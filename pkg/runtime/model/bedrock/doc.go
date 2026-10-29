// Package bedrock is the Amazon Bedrock model provider. It serves Claude
// models through the Anthropic SDK. It serves other chat models through the
// Converse API. It serves embedding models through InvokeModel.
//
// For Claude models, the environment variable AWS_BEARER_TOKEN_BEDROCK
// replaces the access keys of a provider that uses access keys. The variable
// does not affect Converse, embedding, or listing requests. Those requests
// always use the credential of the provider.
//
// An IAM user whose access keys a provider uses needs these IAM actions:
//
//   - bedrock:ListFoundationModels and bedrock:ListInferenceProfiles, to list
//     models and to check the credential.
//   - bedrock:GetInferenceProfile, to resolve an application inference
//     profile ARN.
//   - bedrock:InvokeModel, for Converse requests and for embeddings. AWS
//     authorizes a Converse request with this action.
//   - bedrock:InvokeModelWithResponseStream, for Claude models. The Anthropic
//     SDK streams each answer.
//
// For a system or application inference profile, the policy must allow the
// invoke actions on the profile and on the foundation models that the
// profile copies.
package bedrock
