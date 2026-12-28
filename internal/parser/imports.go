package parser

// from "ui" use { Card, Button, Badge }
// from "ui/forms" use Input as TextInput
// from "components" export { Toast, ToastGroup }
// from "components" export *
// from "styles" export "toast.css"
func (p *parser) parseGoxImport() (GoxImport, error) {
	line := p.line
	p.readIdent() // consume "from"
	p.skipWhitespaceAndComments()

	fromPath, err := p.readQuotedString()
	if err != nil {
		return GoxImport{}, err
	}

	p.skipWhitespaceAndComments()
	action := p.readIdent()
	isExport := false
	switch action {
	case "use":
	case "export":
		isExport = true
	default:
		return GoxImport{}, p.errf("expected 'use' or 'export' in from-import")
	}
	p.skipWhitespaceAndComments()

	var items []ImportItem
	var files []string
	isNamed := false
	isCSS := false
	isWildcard := false
	var listStart, listEnd int
	if p.consume('*') {
		if !isExport {
			return GoxImport{}, p.errf("wildcard '*' is only supported with 'export'")
		}
		p.skipHorizontalSpace()
		if p.peekIdent() == "as" {
			return GoxImport{}, p.errf("wildcard export '*' cannot have an 'as' alias")
		}
		isWildcard = true
	} else if p.consume('{') {
		isNamed = true
		listStart = p.pos
		p.skipWhitespaceAndComments()
		if p.peek() == '"' {
			isCSS = true
			for {
				p.skipWhitespaceAndComments()
				if p.consume('}') {
					break
				}
				f, err := p.readQuotedString()
				if err != nil {
					return GoxImport{}, err
				}
				files = append(files, f)
				p.skipWhitespaceAndComments()
				if !p.consume(',') {
					p.skipWhitespaceAndComments()
					if !p.consume('}') {
						return GoxImport{}, p.errf("expected ',' or '}' in CSS import list")
					}
					break
				}
			}
		} else {
			for {
				p.skipWhitespaceAndComments()
				if p.consume('}') {
					break
				}
				item, err := p.parseImportItem()
				if err != nil {
					return GoxImport{}, err
				}
				items = append(items, item)
				p.skipWhitespaceAndComments()
				if !p.consume(',') {
					p.skipWhitespaceAndComments()
					if !p.consume('}') {
						return GoxImport{}, p.errf("expected ',' or '}' in import list")
					}
					break
				}
			}
		}
		if isExport && len(items) == 0 && len(files) == 0 {
			return GoxImport{}, p.errf("expected at least one symbol or CSS file in export list")
		}
		listEnd = p.pos - 1
	} else if p.peek() == '"' {
		isCSS = true
		f, err := p.readQuotedString()
		if err != nil {
			return GoxImport{}, err
		}
		files = append(files, f)
	} else if isExport {
		return GoxImport{}, p.errf("expected '*', '{', or quoted CSS path after 'export'")
	} else {
		item, err := p.parseImportItem()
		if err != nil {
			return GoxImport{}, err
		}
		items = append(items, item)
	}

	return GoxImport{
		From:       fromPath,
		IsExport:   isExport,
		IsWildcard: isWildcard,
		IsNamed:    isNamed,
		IsCSS:      isCSS,
		Items:      items,
		Files:      files,
		Line:       line,
		Start:      listStart,
		End:        listEnd,
	}, nil
}

func (p *parser) parseImportItem() (ImportItem, error) {
	name := p.readIdent()
	if name == "" {
		return ImportItem{}, p.errf("expected imported symbol name")
	}
	p.skipHorizontalSpace()
	alias := ""
	if p.peekIdent() == "as" {
		p.readIdent()
		p.skipHorizontalSpace()
		alias = p.readIdent()
		if alias == "" {
			return ImportItem{}, p.errf("expected alias after 'as'")
		}
	}
	return ImportItem{Name: name, Alias: alias}, nil
}

func (p *parser) parseGoImports() ([]GoImport, error) {
	p.readIdent() // consume "import"
	p.skipWhitespaceAndComments()

	var imports []GoImport
	if p.consume('(') {
		for {
			p.skipWhitespaceAndComments()
			if p.eof() {
				return nil, p.errf("unterminated import block")
			}
			if p.consume(')') {
				break
			}
			imp, err := p.parseSingleGoImport()
			if err != nil {
				return nil, err
			}
			imports = append(imports, imp)
		}
	} else {
		imp, err := p.parseSingleGoImport()
		if err != nil {
			return nil, err
		}
		imports = append(imports, imp)
	}
	return imports, nil
}

func (p *parser) parseSingleGoImport() (GoImport, error) {
	line := p.line
	alias := ""
	if p.peek() != '"' {
		if p.peek() == '.' || p.peek() == '_' {
			alias = string(p.advance())
		} else {
			alias = p.readIdent()
		}
		p.skipHorizontalSpace()
	}
	path, err := p.readQuotedString()
	if err != nil {
		return GoImport{}, err
	}
	return GoImport{Alias: alias, Path: path, Line: line}, nil
}
