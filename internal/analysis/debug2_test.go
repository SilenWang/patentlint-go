package analysis

import "testing"

func TestDebugWB(t *testing.T) {
	t.Logf("wbm(processor analyzes, processor) = %v", wordBoundaryMatch("processor analyzes", "processor"))
	t.Logf("wbm(processor, processor analyzes) = %v", wordBoundaryMatch("processor", "processor analyzes"))
	t.Logf("intros c1 = %v", ExtractIntroductions("a system comprising: a processor; and a memory storing instructions that, when executed, cause the system to analyze a patent draft."))
}
