package flow

type Label uint8

const (
	Untrusted Label = 1 << iota
	Private
)

var labelNames = []struct {
	label Label
	name  string
}{
	{Private, "private"},
	{Untrusted, "untrusted"},
}

func (l Label) Names() []string {
	var names []string
	for _, ln := range labelNames {
		if l&ln.label != 0 {
			names = append(names, ln.name)
		}
	}
	return names
}

type Sink uint8

const (
	None Sink = iota
	Write
	Egress
)

func (s Sink) String() string {
	switch s {
	case Write:
		return "write"
	case Egress:
		return "egress"
	}
	return ""
}

type Method struct {
	Sources Label
	Sink    Sink
}

type namespace struct {
	fallback Method
	methods  map[string]Method
}

var (
	pure        = Method{}
	untrustedIn = Method{Sources: Untrusted}
	privateIn   = Method{Sources: Private}
	fileIn      = Method{Sources: Private | Untrusted}
	egress      = Method{Sink: Egress}
	write       = Method{Sink: Write}
)

var table = map[string]namespace{
	"HTTP": {
		fallback: Method{Sources: Untrusted, Sink: Egress},
		methods:  map[string]Method{"client": pure},
	},
	"DB": {
		fallback: Method{Sources: Private, Sink: Write},
		methods: map[string]Method{
			"query":       privateIn,
			"query_one":   privateIn,
			"exec":        {Sources: Private, Sink: Write},
			"transaction": {Sources: Private, Sink: Write},
		},
	},
	"FS": {
		fallback: Method{Sources: Private | Untrusted, Sink: Write},
		methods: map[string]Method{
			"read": fileIn, "read_lines": fileIn, "read_bytes": fileIn,
			"list": fileIn, "list_recursive": fileIn, "stat": fileIn,
			"exists": fileIn, "is_binary": fileIn,
			"write": write, "write_with": write, "write_bytes": write,
			"write_tracked": write, "write_tracked_with": write,
			"delete": write, "mkdir": write, "copy": write,
			"with_session": pure,
		},
	},
	"Cred": {
		fallback: privateIn,
		methods: map[string]Method{
			"identity_token": privateIn, "access_token": privateIn, "secret": privateIn,
			"fetch_authed": {Sources: Private | Untrusted, Sink: Egress},
		},
	},
	"Kafka": {
		fallback: Method{Sources: Untrusted, Sink: Egress},
		methods: map[string]Method{
			"read_message": untrustedIn, "write_message": egress,
			"commit": pure, "create_topic": pure, "ping": pure,
		},
	},
	"Rabbit": {
		fallback: Method{Sources: Untrusted, Sink: Egress},
		methods: map[string]Method{
			"consume": untrustedIn, "publish": egress,
			"ack": pure, "queue_size": pure, "ping": pure,
		},
	},
	"Redis": {
		fallback: Method{Sources: Untrusted, Sink: Egress},
		methods: map[string]Method{
			"lpop": untrustedIn, "brpop": untrustedIn, "get": untrustedIn, "xread_next": untrustedIn,
			"lpush": egress, "rpush": egress, "set": egress, "publish": egress, "xadd": egress,
			"del": write, "llen": pure, "ping": pure,
		},
	},
	"SQS": {
		fallback: Method{Sources: Untrusted, Sink: Egress},
		methods: map[string]Method{
			"receive_message": untrustedIn, "send_message": egress,
			"delete_message": write, "create_queue": pure, "queue_size": pure, "ping": pure,
		},
	},
	"Subprocess": {fallback: Method{Sources: Untrusted, Sink: Egress}},
	"JSON":       {fallback: pure},
	"Crypto":     {fallback: pure},
	"Time":       {fallback: pure},
	"Clock":      {fallback: pure},
	"Diff":       {fallback: pure},
	"Fuzzy":      {fallback: pure},
	"Path":       {fallback: pure},
	"Metric":     {fallback: pure},
	"Log":        {fallback: pure},
	"Checkpoint": {fallback: pure},
	"Label":      {fallback: pure},
}

func Lookup(ns, method string) Method {
	n, ok := table[ns]
	if !ok {
		return untrustedIn
	}
	if m, ok := n.methods[method]; ok {
		return m
	}
	return n.fallback
}

func Summary(ns string) (Label, map[Sink]bool) {
	n, ok := table[ns]
	if !ok {
		return Untrusted, map[Sink]bool{}
	}
	sources := n.fallback.Sources
	sinks := map[Sink]bool{}
	if n.fallback.Sink != None {
		sinks[n.fallback.Sink] = true
	}
	for _, m := range n.methods {
		sources |= m.Sources
		if m.Sink != None {
			sinks[m.Sink] = true
		}
	}
	return sources, sinks
}

func Declared(ns, method string) bool {
	n, ok := table[ns]
	if !ok {
		return false
	}
	if n.methods == nil {
		return true
	}
	_, listed := n.methods[method]
	return listed
}
