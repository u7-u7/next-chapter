package careersparse

import "testing"

func TestBilingualRanking(t *testing.T) {
	for _, pair := range [][2]string{{"K8s", "负责 Kubernetes 集群管理"}, {"machine learning", "机器学习工程师"}, {"降低成本", "降本增效"}, {"前端开发", "Frontend JavaScript"}, {"Postgres", "PostgreSQL"}} {
		q := Encode(pair[0])
		if score := q.Cosine(Encode(pair[1])); score <= q.Cosine(Encode("财务报表")) || score > 1 {
			t.Fatal("related document did not rank first")
		}
	}
	for _, pair := range [][2]string{{"Java", "JavaScript"}, {"C#", "C++"}, {"!!!", "???"}, {"Go", "Google"}} {
		if Encode(pair[0]).Cosine(Encode(pair[1])) != 0 {
			t.Fatal("unrelated tokens matched")
		}
	}
	if Encode("SQL").Cosine(Encode("sql sql SQL")) != 1 {
		t.Fatal("repetition changed score")
	}
}
