// Firebase のログインのエラーを、画面に出す日本語にする。
import { FirebaseError } from 'firebase/app'

const messages: Record<string, string> = {
  'auth/invalid-email': 'メールアドレスの形が正しくありません。',
  'auth/missing-email': 'メールアドレスを入力してください。',
  'auth/missing-password': 'パスワードを入力してください。',
  // 「メールが違う」のか「パスワードが違う」のかは、わざと区別しない（登録の有無を知られないように）
  'auth/invalid-credential': 'メールアドレスかパスワードが違います。',
  'auth/invalid-login-credentials': 'メールアドレスかパスワードが違います。',
  'auth/wrong-password': 'メールアドレスかパスワードが違います。',
  'auth/user-not-found': 'メールアドレスかパスワードが違います。',
  'auth/email-already-in-use': 'このメールアドレスはすでに登録されています。「ログイン」からお入りください。',
  'auth/weak-password': 'パスワードは6文字以上にしてください。',
  'auth/password-does-not-meet-requirements': 'パスワードの条件を満たしていません。',
  'auth/too-many-requests': '試した回数が多すぎます。しばらく待ってから、もう一度お試しください。',
  'auth/network-request-failed': '通信できませんでした。通信状態を確かめて、もう一度お試しください。',
  'auth/popup-blocked': 'ポップアップがブロックされました。ブラウザの設定でポップアップを許可してください。',
  'auth/account-exists-with-different-credential':
    'このメールアドレスは別の方法（メールアドレス or Google）で登録されています。登録したときの方法でログインしてください。',
  'auth/user-disabled': 'このアカウントは利用できません。',
  'auth/operation-not-allowed': 'このログイン方法は今は使えません。',
  'auth/credential-already-in-use':
    'このアカウントはすでに使われています。ゲストのデータは引き継げないので、いったんログアウトして、そのアカウントでログインしてください。',
  'auth/provider-already-linked': 'すでにこの方法で登録されています。',
  'auth/requires-recent-login': '時間がたったので、もう一度ゲストで試すところからやり直してください。',
  'auth/unauthorized-domain': 'このアドレスからのログインは許可されていません（Firebase の「承認済みドメイン」を確認してください）。',
}

/** ユーザーが自分でポップアップを閉じたなど、エラーとして見せなくてよいもの */
const silentCodes = new Set(['auth/popup-closed-by-user', 'auth/cancelled-popup-request', 'auth/user-cancelled'])

/** 画面に出すメッセージを返す。出さなくてよいエラーなら null。 */
export function authErrorMessage(err: unknown): string | null {
  if (err instanceof FirebaseError) {
    if (silentCodes.has(err.code)) return null
    return messages[err.code] ?? `ログインできませんでした（${err.code}）。`
  }
  return 'ログインできませんでした。もう一度お試しください。'
}
