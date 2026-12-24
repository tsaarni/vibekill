// The pattern/long-condition check reports boolean expressions with many terms.

package patterns

import "github.com/tsaarni/vibekill"

func (c ConditionConfig) longCondition(p *vibekill.Pass) {
	for _, f := range code(p.Files) {
		for _, fn := range f.Funcs {
			for _, cond := range fn.Conditions {
				if cond.Terms > c.Terms {
					p.Report(cond.Span, "condition joins %d terms with && or || (max %d): name what it checks in a function, or in variables for its parts", cond.Terms, c.Terms)
				}
			}
		}
	}
}
