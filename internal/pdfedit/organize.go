package pdfedit

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

var (
	ErrSigned      = errors.New("pdfedit: cannot rewrite a signed document")
	ErrDestination = errors.New("pdfedit: invalid page destination")
	ErrReverse     = errors.New("pdfedit: select at least two pages to reverse")
	ErrUnchanged   = errors.New("pdfedit: unchanged page order")
)

// rewrite keeps the original catalog, page objects and resources. Validate the
// serialized document before the caller can replace the source file.
func rewrite(ctx context.Context, data []byte, password string, cmd model.CommandMode, edit func(*model.Context) error) ([]byte, error) {
	if err := check(data); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	err := wrap("edit", func() error {
		conf := config(password)
		conf.Cmd = cmd
		doc, err := api.ReadAndValidate(ctx, bytes.NewReader(data), conf)
		if err != nil {
			return err
		}
		for _, revision := range doc.Signatures {
			for _, field := range revision {
				if field.Signed {
					return ErrSigned
				}
			}
		}
		if err := edit(doc); err != nil {
			return err
		}
		if err := api.Write(ctx, doc, &out, conf); err != nil {
			return err
		}
		if out.Len() > MaxSize {
			return ErrTooLarge
		}
		return api.Validate(ctx, bytes.NewReader(out.Bytes()), config(password), nil)
	})
	if err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

const (
	MovePages    = "move"
	ReversePages = "reverse"
	BlankBefore  = "blank-before"
	BlankAfter   = "blank-after"
)

// Arrange follows PdfCraft's move_pages and reverse_pages semantics. The
// destination is the first selected page's 1-based position in the result.
func Arrange(ctx context.Context, data []byte, pages []int, op string, destination int, password string) ([]byte, error) {
	if len(pages) == 0 {
		return nil, ErrNoPages
	}
	pages = slices.Clone(pages)
	slices.Sort(pages)
	pages = slices.Compact(pages)
	cmd := model.INSERTPAGESAFTER
	if op == BlankBefore {
		cmd = model.INSERTPAGESBEFORE
	}
	return rewrite(ctx, data, password, cmd, func(doc *model.Context) error {
		if pages[0] < 1 || pages[len(pages)-1] > doc.PageCount {
			return ErrNoPages
		}
		root, err := doc.Pages()
		if err != nil {
			return err
		}
		all, err := flatPages(ctx, doc, *root)
		if err != nil {
			return err
		}
		kids := make(types.Array, 0, len(all)+len(pages))
		switch op {
		case MovePages:
			if destination < 1 || destination > len(all)-len(pages)+1 {
				return ErrDestination
			}
			var moving types.Array
			for i, ref := range all {
				if _, selected := slices.BinarySearch(pages, i+1); selected {
					moving = append(moving, ref)
				} else {
					kids = append(kids, ref)
				}
			}
			kids = slices.Insert(kids, destination-1, moving...)
			if slices.Equal(all, kids) {
				return ErrUnchanged
			}
		case ReversePages:
			if len(pages) < 2 {
				return ErrReverse
			}
			kids = slices.Clone(all)
			for i, p := range pages {
				kids[p-1] = all[pages[len(pages)-1-i]-1]
			}
		case BlankBefore, BlankAfter:
			for i, ref := range all {
				if _, selected := slices.BinarySearch(pages, i+1); !selected {
					kids = append(kids, ref)
					continue
				}
				page, err := doc.DereferenceDict(ref)
				if err != nil {
					return err
				}
				blank := types.Dict{"Type": types.Name("Page"), "Parent": *root, "Resources": types.NewDict()}
				for _, key := range []string{"MediaBox", "CropBox", "Rotate", "UserUnit"} {
					if obj := page[key]; obj != nil {
						blank[key] = obj
					}
				}
				empty, err := doc.IndRefForNewObject(blank)
				if err != nil {
					return err
				}
				if op == BlankBefore {
					kids = append(kids, *empty, ref)
				} else {
					kids = append(kids, ref, *empty)
				}
			}
		default:
			return fmt.Errorf("pdfedit: unknown arrangement %q", op)
		}
		tree, err := doc.DereferenceDict(*root)
		if err != nil {
			return err
		}
		tree["Kids"], tree["Count"] = kids, types.Integer(len(kids))
		doc.PageCount = len(kids)
		return nil
	})
}

// Like PdfCraft's rebuild, materialize inherited page attributes before
// reparenting. Walk once, including PDFs with nested page trees.
func flatPages(ctx context.Context, doc *model.Context, root types.IndirectRef) (types.Array, error) {
	keys := [...]string{"MediaBox", "CropBox", "Rotate", "Resources"}
	var refs types.Array
	visit := model.NewPageTreeVisit()
	var walk func(types.IndirectRef, [len(keys)]types.Object) error
	walk = func(ref types.IndirectRef, attrs [len(keys)]types.Object) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		id := ref.ObjectNumber.Value()
		if err := visit.Enter(id); err != nil {
			return err
		}
		defer visit.Leave(id)
		node, err := doc.DereferencePageNodeDict(ref)
		if err != nil {
			return err
		}
		for i, key := range keys {
			if value := node[key]; value != nil {
				attrs[i] = value
			}
		}
		if *node.Type() == "Page" {
			for i, key := range keys {
				if attrs[i] != nil {
					node[key] = attrs[i]
				}
			}
			node["Parent"] = root
			refs = append(refs, ref)
			return nil
		}
		kids, err := doc.DereferenceArray(node["Kids"])
		if err != nil {
			return err
		}
		for _, kid := range kids {
			child, ok := kid.(types.IndirectRef)
			if !ok {
				return errors.New("pdfedit: invalid page reference")
			}
			if err := walk(child, attrs); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(root, [len(keys)]types.Object{}); err != nil {
		return nil, err
	}
	if len(refs) != doc.PageCount {
		return nil, errors.New("pdfedit: inconsistent page count")
	}
	return refs, nil
}
