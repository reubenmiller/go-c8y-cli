// Package mqttshare lets several c8y processes of one computer user share one
// MQTT connection: the first command which stays connected owns it, and later
// commands for the same tenant, endpoint and device join it through a local
// socket. A client ID must be connected once only, as the broker closes (or on
// Core MQTT silently starves) the older connection of a client ID.
//
// Ownership is an operating system lock on a file in a folder which only the
// current user can open. The socket carries messages and the identity of the
// login, never a password, token, key or certificate.
package mqttshare
