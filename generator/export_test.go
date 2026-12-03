package generator

// RenderedFile is a generated file kept in memory, for the tests.
type RenderedFile = renderedFile

// Render returns the files that Generate writes, without writing them.
func (g *Generator) Render(structName string, opt GenerateOption) ([]RenderedFile, error) {
	sg, err := g.prepare(structName, opt)
	if err != nil {
		return nil, err
	}

	return sg.render()
}
