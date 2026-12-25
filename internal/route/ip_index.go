package route

import (
	"encoding/binary"
	"net"
	"sort"
)

type indexedResource struct {
	resource Resource
	start    uint32
	end      uint32
	order    int
}

type node struct {
	resource indexedResource
	maxEnd   uint32
	left     *node
	right    *node
}

type IPIndex struct {
	root *node
}

func NewIPIndex(resources []Resource) *IPIndex {
	indexed := make([]indexedResource, 0, len(resources))
	for order, resource := range resources {
		start, startOK := ipv4Uint32(resource.IPMin)
		end, endOK := ipv4Uint32(resource.IPMax)
		if !startOK || !endOK || start > end {
			continue
		}
		indexed = append(indexed, indexedResource{resource: resource, start: start, end: end, order: order})
	}
	sort.SliceStable(indexed, func(i, j int) bool { return indexed[i].start < indexed[j].start })
	return &IPIndex{root: build(indexed)}
}

func build(resources []indexedResource) *node {
	if len(resources) == 0 {
		return nil
	}
	middle := len(resources) / 2
	n := &node{resource: resources[middle]}
	n.left = build(resources[:middle])
	n.right = build(resources[middle+1:])
	n.maxEnd = n.resource.end
	if n.left != nil && n.left.maxEnd > n.maxEnd {
		n.maxEnd = n.left.maxEnd
	}
	if n.right != nil && n.right.maxEnd > n.maxEnd {
		n.maxEnd = n.right.maxEnd
	}
	return n
}

func (i *IPIndex) Match(destination net.IP, protocol string, port int) (Resource, bool) {
	return i.match(destination, protocol, port, false, nil)
}

// A DNS record can contribute an IP rule without an application ID.
// Select the last matching rule that can actually open a TCP tunnel.
func (i *IPIndex) tcpTunnel(ip net.IP, port int) (Resource, bool) {
	return i.match(ip, "tcp", port, true, func(r Resource) bool {
		return !r.EnableTCPPrefL3 && r.AppID != ""
	})
}

func (i *IPIndex) service(ip net.IP, network string, port int) (Resource, bool) {
	if network == "tcp" {
		if r, ok := i.tcpTunnel(ip, port); ok {
			return r, true
		}
	}
	return i.Match(ip, network, port)
}

// MatchPacket excludes services handled by the application tunnel.
func (i *IPIndex) MatchPacket(ip net.IP, protocol string, port int) (Resource, bool) {
	return i.match(ip, protocol, port, false, func(r Resource) bool { return protocol != "tcp" || r.EnableTCPPrefL3 })
}

func (i *IPIndex) match(destination net.IP, protocol string, port int, preferLast bool, accept func(Resource) bool) (Resource, bool) {
	ip, ok := ipv4Uint32(destination)
	if !ok || i == nil || i.root == nil {
		return Resource{}, false
	}
	var best *indexedResource
	i.root.match(ip, protocol, port, preferLast, accept, &best)
	if best == nil {
		return Resource{}, false
	}
	return best.resource, true
}

func (n *node) match(ip uint32, protocol string, port int, preferLast bool, accept func(Resource) bool, best **indexedResource) {
	if n.maxEnd < ip {
		return
	}
	if n.left != nil && n.left.maxEnd >= ip {
		n.left.match(ip, protocol, port, preferLast, accept, best)
	}
	resource := &n.resource
	if resource.start <= ip && ip <= resource.end &&
		resource.resource.matches(protocol, port) &&
		(accept == nil || accept(resource.resource)) &&
		(*best == nil || (!preferLast && resource.order < (*best).order) || (preferLast && resource.order > (*best).order)) {
		*best = resource
	}
	if resource.start <= ip && n.right != nil && n.right.maxEnd >= ip {
		n.right.match(ip, protocol, port, preferLast, accept, best)
	}
}

func ipv4Uint32(ip net.IP) (uint32, bool) {
	ip = ip.To4()
	if ip == nil {
		return 0, false
	}
	return binary.BigEndian.Uint32(ip), true
}
