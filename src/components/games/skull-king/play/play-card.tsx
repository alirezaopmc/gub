"use client";

import styles from "@/components/games/skull-king/play/styles/play.module.css";
import {
  CardImage,
  cardImageLabel,
} from "@/components/games/skull-king/shared/card-image";
import { parseGoCardId } from "@/lib/games/skull-king/session/go-view-adapter";

export function PlayingCard({
  cardId,
  faceDown,
  onClick,
  small,
  playable,
}: {
  cardId?: string;
  faceDown?: boolean;
  onClick?: () => void;
  small?: boolean;
  playable?: boolean;
}) {
  const card = faceDown || !cardId ? undefined : parseGoCardId(cardId);
  const label = cardImageLabel(card, faceDown);
  return (
    <button
      type="button"
      aria-label={onClick ? `Play ${label}` : label}
      className={`${styles.card} ${small ? styles.cardSmall : ""} ${onClick ? styles.cardClickable : ""} ${playable ? styles.cardPlayable : ""}`}
      onClick={onClick}
      disabled={!onClick}
    >
      <CardImage
        card={card}
        faceDown={faceDown}
        className={styles.cardImage}
        width={120}
        height={168}
      />
    </button>
  );
}
