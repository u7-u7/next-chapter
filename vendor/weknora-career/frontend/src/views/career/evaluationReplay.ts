import type { EvaluationCase, EvaluationDataset, EvaluationObservation, EvaluationPairedReplay } from '@/types/careerEvaluation'
import type { EvaluationRun } from '@/types/careerEvaluationRun'
import { comparable, exactSpan } from './evaluation'
import { validEvaluationRun } from './evaluationRun'

export type EvaluationReplayRecord = EvaluationObservation | EvaluationRun

const terminal = new Set<EvaluationRun['status']>(['succeeded', 'partial', 'cancelled', 'failed'])

export function canReplayEvaluation(record: EvaluationReplayRecord) {
  return 'origin' in record ? record.origin === 'manual_observation' : terminal.has(record.status)
}

export function pairedReplaySelection(first: EvaluationReplayRecord, second: EvaluationObservation) {
  if (!('origin' in first) || !first.retrieval || !second.retrieval || !comparable(first, second)) return null
  return first.retrieval.arm === 'native' ? { native: first, openviking: second } : { native: second, openviking: first }
}

function retrieval(caseData: EvaluationCase, status: string, rank: string[], k: number) {
  const labelled = caseData.annotation_state === 'human_confirmed'
  const assessed = status === 'succeeded' && labelled && caseData.relevant_evidence_ids.length > 0
  const prefix = new Set(rank.slice(0, k))
  const annotation = !labelled ? 'unlabeled' : caseData.relevant_evidence_ids.length ? 'has_relevant_evidence' : 'confirmed_empty'
  return {
    status,
    annotation,
    // An empty successful ranking is observed data. A failed arm has no
    // measured ranking, so missing evidence cannot be inferred from it.
    empty_successful_ranking: status === 'succeeded' && rank.length === 0,
    missing_relevant_ids: assessed ? caseData.relevant_evidence_ids.filter(id => !prefix.has(id)) : null,
  }
}

function manualCases(dataset: EvaluationDataset, record: EvaluationObservation) {
  if (record.report.k !== record.k || record.report.total_cases !== dataset.cases.length ||
      record.cases.length !== dataset.cases.length || record.report.cases.length !== dataset.cases.length) {
    throw new Error('Evaluation case set changed')
  }
  const observations = new Map(record.cases.map(value => [value.case_id, value]))
  const evidence = new Map(dataset.evidence.map(value => [value.id, value]))
  return dataset.cases.map((c, i) => {
    const raw = observations.get(c.id)
    const metrics = record.report.cases[i]
    if (!raw || metrics?.case_id !== c.id || raw.retrieved_evidence_ids.some(id => !evidence.has(id))) {
      throw new Error('Evaluation case or ranking changed')
    }
    const citations = raw.citations.map(value => {
      const quote = exactSpan(raw.answer, value.answer_start, value.answer_end)
      const source = evidence.get(value.evidence_id)
      const span = value.source_span
      if (quote === null || !source || !!raw.generated_answer !== !!span ||
          (span && exactSpan(source.quote, span.start, span.end) !== span.quote)) throw new Error('Invalid citation binding')
      return { ...value, answer_quote: quote, ...(record.retrieval ? {
        outside_retrieved_context: !raw.retrieved_evidence_ids.includes(value.evidence_id),
      } : {}) }
    })
    return {
      case_id: c.id,
      ...retrieval(c, raw.state === 'observed' ? 'succeeded' : raw.state, raw.retrieved_evidence_ids, record.k),
      observation: raw.state,
      reason: raw.reason,
      rank: raw.state === 'observed' ? raw.retrieved_evidence_ids : null,
      reported_latency_ms: raw.reported_latency_ms,
      answer: raw.answer,
      citations,
      ...(raw.generated_answer ? { generated_answer: raw.generated_answer } : {}),
      metrics,
    }
  })
}

function liveCases(dataset: EvaluationDataset, run: EvaluationRun) {
  return dataset.cases.map((c, i) => {
    const native = run.native?.cases[i]
    const remote = run.cases[i]
    if (!remote || (run.native_status === 'succeeded' && !native)) throw new Error('Evaluation result is incomplete')
    const nativeHits = run.native_status === 'succeeded' ? native?.hits ?? null : null
    const remoteHits = remote.status === 'succeeded' ? remote.hits : null
    return {
      case_id: c.id,
      native: {
        ...retrieval(c, run.native_status, nativeHits?.map(v => v.evidence_id) ?? [], run.disclosure.k),
        rank: nativeHits,
        elapsed_ms: native?.query_elapsed_ms ?? null,
        metrics: run.native_report?.metrics?.cases[i] ?? null,
      },
      openviking: {
        ...retrieval(c, remote.status, remoteHits?.map(v => v.evidence_id) ?? [], run.disclosure.k),
        rank: remoteHits,
        elapsed_ms: remote.query_elapsed_ms,
        safe_code: remote.safe_code,
        delivery_may_have_occurred: remote.delivery_may_have_occurred,
        metrics: run.openviking_report?.metrics?.cases[i] ?? null,
      },
    }
  })
}

export async function evaluationReplayReport(dataset: EvaluationDataset, record: EvaluationReplayRecord) {
  if (dataset.id !== record.dataset_id || dataset.revision !== record.dataset_revision || !canReplayEvaluation(record)) {
    throw new Error('Evaluation revision or state changed')
  }
  const corpus = {
    id: dataset.id, revision: dataset.revision, title: dataset.title,
    evidence: dataset.evidence, cases: dataset.cases,
  }
  const schema = 'career-evaluation-replay/v1'
  if ('origin' in record) {
    return {
      schema, dataset: corpus, mode: 'manual_observation' as const,
      record_id: record.id, created_at: record.created_at, k: record.k,
      provider_label: record.provider_label, provider_verification: record.provider_verification,
      ...(record.retrieval ? { retrieval: record.retrieval } : {}),
      cases: manualCases(dataset, record), metrics: record.report,
    }
  }
  if (!await validEvaluationRun(record, dataset)) throw new Error('Evaluation disclosure changed')
  const disclosure = record.disclosure
  return {
    schema, dataset: corpus, mode: 'server_retrieval' as const,
    record_id: record.id, status: record.status, safe_code: record.safe_code,
    created_at: record.created_at, confirmed_at: record.confirmed_at, updated_at: record.updated_at,
    k: disclosure.k, answer_evaluation: 'not_generated',
    execution: {
      protocol: disclosure.protocol_version, purpose: disclosure.purpose, payload_digest: record.payload_digest,
      native_algorithm: disclosure.native_algorithm, native_engine_version: disclosure.native_engine_version,
      index_build_ms: record.native?.index_build_ms ?? null,
      openviking_destination: disclosure.destination, openviking_recipient_digest: disclosure.recipient_digest,
      manifest: disclosure.manifest,
      // Preserve the query protocol and corpus references without exporting a
      // reusable wire request or the account/user routing values.
      query_protocol: { method: 'POST', path: '/api/v1/search/find', context_type: 'memory', level: 2, read_content: false },
    },
    cases: liveCases(dataset, record),
    native_report: record.native_report,
    openviking_report: record.openviking_report,
  }
}

function comparisonCase<T extends ReturnType<typeof liveCases>[number]['native']>(retrieved: T, review: ReturnType<typeof manualCases>[number]) {
  const rank = retrieved.rank?.map(item => item.evidence_id) ?? null
  if (JSON.stringify(rank) !== JSON.stringify(review.rank)) throw new Error('Paired observation ranking changed')
  const citationOrdinals = (match: (item: typeof review.citations[number]) => boolean) =>
    review.citations.flatMap((item, i) => match(item) ? [i + 1] : [])
  const { rank: _reviewedRank, ...answer } = review
  return {
    retrieval: retrieved, answer,
    findings: {
      retrieval_unavailable: rank === null,
      missing_relevant_ids: retrieved.missing_relevant_ids,
      unsupported_citation_ordinals: citationOrdinals(item => item.support === 'unsupported'),
      unreviewed_citation_ordinals: citationOrdinals(item => item.support === 'unreviewed'),
      outside_rank_citation_ordinals: citationOrdinals(item => item.outside_retrieved_context === true),
    },
  }
}

export async function evaluationPairedReplay(bundle: EvaluationPairedReplay, selection: NonNullable<ReturnType<typeof pairedReplaySelection>>) {
  const { dataset, run, native, openviking } = bundle
  const matches = (value: EvaluationObservation, selected: EvaluationObservation, arm: 'native' | 'openviking') =>
    value.id === selected.id && value.dataset_id === dataset.id && value.dataset_id === selected.dataset_id &&
    value.dataset_revision === dataset.revision && value.dataset_revision === selected.dataset_revision &&
    value.k === run.disclosure.k && value.retrieval?.arm === arm &&
    value.retrieval.run_id === run.id && value.retrieval.payload_digest === run.payload_digest &&
    value.retrieval.payload_digest === selected.retrieval?.payload_digest && value.retrieval.run_id === selected.retrieval.run_id
  if (!matches(native, selection.native, 'native') || !matches(openviking, selection.openviking, 'openviking') ||
      !comparable(native, openviking)) throw new Error('Paired observations changed')
  const replay = await evaluationReplayReport(dataset, run)
  if (replay.mode !== 'server_retrieval') throw new Error('Expected saved retrieval run')
  const left = manualCases(dataset, native), right = manualCases(dataset, openviking)
  const { cases: rankings, mode: _mode, schema: _schema, answer_evaluation: _answerEvaluation, ...retrievalRun } = replay
  const record = (row: EvaluationObservation) => ({
    id: row.id, created_at: row.created_at, provider_label: row.provider_label,
    provider_verification: row.provider_verification, metrics: row.report,
  })
  return {
    ...retrievalRun,
    schema: 'career-evaluation-comparison/v1' as const,
    answer_comparison: left.some(c => c.generated_answer) ? 'saved_model_pairs' as const : 'user_reported' as const,
    observations: { native: record(native), openviking: record(openviking) },
    cases: rankings.map((row, i) => {
      const nativeReview = left[i], ovReview = right[i]
      if (nativeReview?.case_id !== row.case_id || ovReview?.case_id !== row.case_id) throw new Error('Paired case changed')
      return { case_id: row.case_id, native: comparisonCase(row.native, nativeReview), openviking: comparisonCase(row.openviking, ovReview) }
    }),
  }
}
