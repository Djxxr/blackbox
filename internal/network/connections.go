package network

import (
	"cmp"
	"runtime"
	"slices"
)

type Program struct {
	Name string `json:"name"`
	TCP  int    `json:"tcp"`
	UDP  int    `json:"udp"`
}

type Connections struct {
	Programs []Program `json:"programs"`
	Used     int       `json:"used"`
	Limit    int       `json:"limit"`
}

const mostPrograms = 30

var rest = map[bool]string{true: "System", false: "Other accounts and the system"}[runtime.GOOS == "windows"]

type socket struct {
	pid  uint32
	port uint16
	udp  bool
}

func Count(names map[uint32]string) (Connections, error) {
	list, first, last, err := sockets()
	if err != nil {
		return Connections{}, err
	}
	return tally(list, first, last, names), nil
}

func tally(list []socket, first, last uint16, names map[uint32]string) Connections {
	programs := map[string]*Program{}
	ports := [2]map[uint16]bool{{}, {}}
	for _, one := range list {
		name := names[one.pid]
		if name == "" {
			name = rest
		}
		if programs[name] == nil {
			programs[name] = &Program{Name: name}
		}
		kind := 0
		if one.udp {
			programs[name].UDP++
			kind = 1
		} else {
			programs[name].TCP++
		}
		if one.port >= first && one.port <= last {
			ports[kind][one.port] = true
		}
	}
	result := Connections{Programs: []Program{}, Used: max(len(ports[0]), len(ports[1])), Limit: int(last) - int(first) + 1}
	for _, program := range programs {
		result.Programs = append(result.Programs, *program)
	}
	slices.SortFunc(result.Programs, func(a, b Program) int {
		return cmp.Or(cmp.Compare(b.TCP+b.UDP, a.TCP+a.UDP), cmp.Compare(a.Name, b.Name))
	})
	result.Programs = result.Programs[:min(len(result.Programs), mostPrograms)]
	return result
}
