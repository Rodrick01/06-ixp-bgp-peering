// Package models holds the data that the topology template is rendered from.
package models

// Node is one Containerlab node: a router, a host or a bridge.
type Node struct {
	Name     string
	Kind     string
	Image    string
	MgmtIPv4 string
	Ports    []string
	Binds    []string
	Exec     []string
}

// Link connects two node interfaces, written as "node:interface".
type Link struct {
	Endpoints []string
}

// Topology is a whole lab.
type Topology struct {
	Name       string
	MgmtSubnet string
	Nodes      []Node
	Links      []Link
}
