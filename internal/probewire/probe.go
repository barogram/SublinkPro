package probewire

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
)

// ControllerURL is shared by the settings form and the worker.
func ControllerURL(base string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || len(base) > 512 || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Path != "" && u.Path != "/" || strings.HasSuffix(u.Host, ":") {
		return "", errors.New("invalid controller URL")
	}
	local := u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"
	if u.Scheme != "https" && (u.Scheme != "http" || !local) {
		return "", errors.New("HTTPS required outside loopback")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", errors.New("invalid controller port")
		}
	}
	return u.Scheme + "://" + u.Host, nil
}

type Job struct {
	ID        int
	Link      string
	Timeout   int
	Parallel  int
	Download  bool
	Alternate bool
	Providers []string
}
type Result struct {
	ID        int
	Status    string
	Alternate bool
	Code      int
	Delay     int64
	Bytes     int64
	Mbps      float64
	Services  map[string][2]string
}

type Batch struct {
	Ticket string
	Jobs   []Job
}
type Message struct {
	URL      string
	Busy     bool
	Platform string
	Ticket   string
	Results  []Result
}
