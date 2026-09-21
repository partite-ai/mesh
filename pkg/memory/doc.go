// Package memory holds the memory engine of a mesh.
//
// Each memory store in the configuration database is one partition in the
// mnemonic engine, and a store's scopes are that partition's scopes. This
// package opens the engine, supplies the models and embedders it asks for from
// the configuration, and updates the partition when the configuration
// changes.
//
// The records of memory are kept apart from the configuration database and the
// conversation database, in whatever store the application opens.
package memory
