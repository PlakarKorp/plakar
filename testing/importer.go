package testing

import (
	"context"
	"strings"

	"github.com/PlakarKorp/integration-sdk/location"
	"github.com/PlakarKorp/kloset/connectors"
	"github.com/PlakarKorp/kloset/connectors/importer"
)

type MockImporter struct {
	location string
	typ      string
	origin   string
	root     string
	files    map[string]MockFile

	gen func(chan<- *connectors.Record)
}

func init() {
	importer.Register("mock", 0, NewMockImporter)
}

func NewMockImporter(appCtx context.Context, opts *connectors.Options, name string, config map[string]string) (importer.Importer, error) {
	return &MockImporter{
		location: config["location"],
		typ:      "mock",
		origin:   "mock",
		root:     "/",
	}, nil

}

func (p *MockImporter) SetFiles(files []MockFile) {
	p.files = make(map[string]MockFile)
	for _, file := range files {
		if !strings.HasPrefix(file.Path, "/") {
			file.Path = "/" + file.Path
		}

		// create all the leading directories
		parts := strings.Split(file.Path, "/")
		for i := range parts {
			comp := strings.Join(parts[:i], "/")
			if comp == "" {
				comp = "/"
			}
			if _, ok := p.files[comp]; !ok {
				p.files[comp] = NewMockDir(comp)
			}
		}

		p.files[file.Path] = file
	}
}

func (p *MockImporter) SetGenerator(gen func(chan<- *connectors.Record)) {
	p.gen = gen
}

// SetSource sets the type, origin and root the importer reports: "mock",
// "mock" and "/" unless set.
func (p *MockImporter) SetSource(typ, origin, root string) {
	p.typ, p.origin, p.root = typ, origin, root
}

func (p *MockImporter) Origin() string        { return p.origin }
func (p *MockImporter) Type() string          { return p.typ }
func (p *MockImporter) Root() string          { return p.root }
func (p *MockImporter) Flags() location.Flags { return 0 }

func (p *MockImporter) Import(ctx context.Context, records chan<- *connectors.Record, results <-chan *connectors.Result) (map[string]string, error) {
	defer close(records)

	if p.gen != nil {
		p.gen(records)
	} else {
		for _, file := range p.files {
			records <- file.ScanResult()
		}
	}

	return nil, nil
}

func (p *MockImporter) Ping(ctx context.Context) error {
	return nil
}

func (p *MockImporter) Close(ctx context.Context) error {
	return nil
}
