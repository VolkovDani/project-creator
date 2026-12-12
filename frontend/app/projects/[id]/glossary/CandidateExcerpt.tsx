import type { Occurrence } from '../CandidateDefinition';
import styles from './CandidateExcerpt.module.css';

export default function CandidateExcerpt({ candidate }: { candidate: Occurrence }) {
  return (
    <>
      <span className={candidate.beforeTruncated ? styles.fadeStart : undefined}>
        {candidate.before}
      </span>
      <mark>{candidate.text}</mark>
      <span className={candidate.afterTruncated ? styles.fadeEnd : undefined}>
        {candidate.after}
      </span>
    </>
  );
}
