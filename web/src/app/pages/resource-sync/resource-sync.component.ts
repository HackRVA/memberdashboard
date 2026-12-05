import { Component, DestroyRef, OnInit, inject } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { DatePipe } from '@angular/common';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { MatButtonModule } from '@angular/material/button';
import { MatIconModule } from '@angular/material/icon';
import { MatInputModule } from '@angular/material/input';
import { MatSnackBar } from '@angular/material/snack-bar';
import { switchMap, take, takeWhile, timer } from 'rxjs';
import { ResourceService } from '@md-shared/services';
import {
  ACLSyncEntry,
  ACLSyncExtraReason,
  ACLSyncResponse,
  ACLSyncStatus,
  FixDeviceAction,
} from '@md-shared/types';
import { ActionBarComponent } from '@md-shared/components/action-bar';

type RowInfo = { icon: string; label: string; meaning: string };

const ROW_INFO: Record<ACLSyncStatus, RowInfo> = {
  inSync: {
    icon: 'check_circle',
    label: 'Can get in',
    meaning: 'Active member, and the door has their fob.',
  },
  missing: {
    icon: 'warning',
    label: "Can't get in",
    meaning:
      "Active member, but the door doesn't have their fob, so it won't open for them.",
  },
  extra: {
    icon: 'block',
    label: "Shouldn't get in",
    meaning:
      "This fob doesn't belong to any active member with access, but it still opens the door.",
  },
  unchecked: {
    icon: 'help_outline',
    label: 'Should get in',
    meaning: 'Active member. Not checked against the door yet.',
  },
};

// Why a fob that shouldn't be on the door is there.
const EXTRA_MEANING: Record<ACLSyncExtraReason, string> = {
  inactive:
    "This member's membership is inactive, but their fob still opens the door.",
  noAccess:
    "This member is active but hasn't been given access to this door, yet their fob still opens it.",
  unknown:
    "No member has this fob (it may be an old or replaced fob), but it still opens the door.",
};

// What the banner at the top of the page says.
type Verdict = 'loading' | 'checking' | 'ok' | 'problems' | 'noAnswer';

@Component({
  selector: 'md-resource-sync',
  imports: [
    DatePipe,
    RouterLink,
    MatButtonModule,
    MatIconModule,
    MatInputModule,
    ActionBarComponent,
  ],
  templateUrl: './resource-sync.component.html',
  styleUrl: './resource-sync.component.scss',
})
export class ResourceSyncComponent implements OnInit {
  private readonly _destroyRef: DestroyRef = inject<DestroyRef>(DestroyRef);
  private readonly resourceService = inject(ResourceService);
  private readonly snackBar = inject(MatSnackBar);

  readonly name: string = inject(ActivatedRoute).snapshot.paramMap.get('name');
  readonly rowInfo = ROW_INFO;
  sync: ACLSyncResponse = null;
  filter: string = '';
  checking: boolean = false;
  fixing: boolean = false;

  ngOnInit(): void {
    this.checkDoor();
  }

  get verdict(): Verdict {
    if (!this.sync) return 'loading';
    if (this.sync.deviceListFetched) {
      return this.count('missing') + this.count('extra') ? 'problems' : 'ok';
    }
    return this.checking ? 'checking' : 'noAnswer';
  }

  get visibleEntries(): ACLSyncEntry[] {
    const entries = this.sync?.entries ?? [];
    const filter = this.filter.trim().toLowerCase();
    if (!filter) {
      return entries;
    }
    return entries.filter(
      (e) =>
        e.uid.toLowerCase().includes(filter) ||
        (e.name ?? '').toLowerCase().includes(filter)
    );
  }

  meaning(entry: ACLSyncEntry): string {
    if (entry.status === 'extra' && entry.reason) {
      return EXTRA_MEANING[entry.reason];
    }
    return ROW_INFO[entry.status].meaning;
  }

  count(status: ACLSyncStatus): number {
    return (this.sync?.entries ?? []).filter((e) => e.status === status)
      .length;
  }

  // "1 member" / "2 members"
  plural(n: number, word: string): string {
    return `${n} ${word}${n === 1 ? '' : 's'}`;
  }

  // the API sends Go's zero time when the device hasn't checked in
  hasHeartbeat(lastHeartBeat: string): boolean {
    return new Date(lastHeartBeat).getFullYear() > 1;
  }

  isOnline(lastHeartBeat: string): boolean {
    const elapsed = Date.now() - new Date(lastHeartBeat).getTime();
    return elapsed > 0 && elapsed <= 30 * 60 * 1000;
  }

  timeAgo(when: string): string {
    const seconds = Math.max(
      0,
      Math.round((Date.now() - new Date(when).getTime()) / 1000)
    );
    if (seconds < 60) return 'just now';
    const minutes = Math.round(seconds / 60);
    if (minutes < 60) return `${this.plural(minutes, 'minute')} ago`;
    const hours = Math.round(minutes / 60);
    if (hours < 48) return `${this.plural(hours, 'hour')} ago`;
    return `${this.plural(Math.round(hours / 24), 'day')} ago`;
  }

  // Ask the door for its fob list. It replies over MQTT, so poll until the
  // list has arrived.
  checkDoor(): void {
    this.checking = true;
    this.resourceService
      .fetchDeviceUIDs(this.name)
      .pipe(
        switchMap(() => timer(1000, 2000)),
        switchMap(() => this.resourceService.getACLSync(this.name)),
        take(10),
        takeWhile((sync) => !sync.deviceListFetched, true),
        takeUntilDestroyed(this._destroyRef)
      )
      .subscribe({
        next: (sync) => (this.sync = sync),
        complete: () => (this.checking = false),
        error: () => (this.checking = false),
      });
  }

  addToDoor(entry: ACLSyncEntry): void {
    const ok = confirm(
      `Add ${entry.name}'s fob to the ${this.name} door?\n\n` +
        'They will be able to open this door.'
    );
    if (!ok) return;
    this.resourceService
      .addDeviceUID(this.name, { uid: entry.uid, name: entry.name })
      .subscribe(() =>
        this.reloadSoon(`Added ${entry.name}'s fob to the ${this.name} door`)
      );
  }

  removeFromDoor(entry: ACLSyncEntry): void {
    const ok = confirm(
      `Remove fob ${entry.uid} from the ${this.name} door?\n\n` +
        'It will stop opening this door. ' +
        "This doesn't change anything in the member list."
    );
    if (!ok) return;
    this.resourceService
      .removeDeviceUID(this.name, { uid: entry.uid })
      .subscribe(() =>
        this.reloadSoon(`Removed fob ${entry.uid} from the ${this.name} door`)
      );
  }

  // Add every missing fob, or remove every extra one. The server sends them
  // to the door a couple of seconds apart, so keep reloading until it's done.
  fixAll(action: FixDeviceAction): void {
    const n =
      action === 'addMissing' ? this.count('missing') : this.count('extra');
    const ok = confirm(
      action === 'addMissing'
        ? `Add ${this.plural(n, 'missing member')} to the ${this.name} door?\n\n` +
            'They will all be able to open this door.'
        : `Remove ${this.plural(n, 'fob')} from the ${this.name} door?\n\n` +
            'They will all stop opening this door. ' +
            "This doesn't change anything in the member list."
    );
    if (!ok) return;

    this.fixing = true;
    this.resourceService
      .fixDevice(this.name, action)
      .pipe(
        switchMap((res) => {
          this.snackBar.open(
            `Updating the door: ${this.plural(res.count, 'fob')}, about ` +
              `${Math.max(res.seconds, 2)} seconds`,
            '',
            { duration: 4000 }
          );
          return timer(2000, 3000).pipe(take(Math.ceil(res.seconds / 3) + 2));
        }),
        switchMap(() => this.resourceService.getACLSync(this.name)),
        takeUntilDestroyed(this._destroyRef)
      )
      .subscribe({
        next: (sync) => (this.sync = sync),
        complete: () => (this.fixing = false),
        error: () => (this.fixing = false),
      });
  }

  openDoor(): void {
    if (!confirm(`Unlock the ${this.name} door now?`)) return;
    this.resourceService
      .openResource(this.name)
      .subscribe(() =>
        this.snackBar.open(`Sent "open" to the ${this.name} door`, '', {
          duration: 3000,
        })
      );
  }

  // give the door a moment to confirm before reloading
  private reloadSoon(message: string): void {
    this.snackBar.open(message, '', { duration: 3000 });
    timer(2000)
      .pipe(
        switchMap(() => this.resourceService.getACLSync(this.name)),
        takeUntilDestroyed(this._destroyRef)
      )
      .subscribe((sync) => (this.sync = sync));
  }
}
