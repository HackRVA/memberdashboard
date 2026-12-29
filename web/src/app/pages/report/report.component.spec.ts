import { provideHttpClient } from '@angular/common/http';
import {
  HttpTestingController,
  provideHttpClientTesting,
} from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { ReportComponent } from './report.component';

describe('ReportComponent', () => {
  let fixture: ComponentFixture<ReportComponent>;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [ReportComponent],
      providers: [provideHttpClient(), provideHttpClientTesting()],
    }).compileComponents();

    fixture = TestBed.createComponent(ReportComponent);
    fixture.detectChanges();

    const http = TestBed.inject(HttpTestingController);
    const rows: [string, number][] = [
      ['Nov-21', 10],
      ['Dec-21', 15],
      ['Jan-22', 12],
      ['Feb-22', 14],
    ];
    http.expectOne('/api/reports/churn').flush({ churn: 2 });
    http.expectOne('/api/reports/membercounts').flush([
      { rows },
      ...rows.map(([title, count]) => ({
        options: { title },
        rows: [['Classic', count]],
      })),
    ]);
    fixture.detectChanges();
  });

  function labels(selector: string): string[] {
    const host: HTMLElement = fixture.nativeElement;
    return Array.from(host.querySelectorAll(selector), (element) =>
      element.getAttribute('aria-label')
    );
  }

  it('shows the latest year and calculates January change from December', () => {
    expect(labels('.tier-segment')).toEqual([
      'Jan-22, Classic: 12 members',
      'Feb-22, Classic: 14 members',
    ]);
    expect(labels('.net-change-bar')).toEqual([
      'Jan-22: -3 members',
      'Feb-22: +2 members',
    ]);
  });

  it('updates both histories when selecting a month in another year', () => {
    const component = fixture.componentInstance;
    component.updateMembershipDistributionChart(
      component.membershipDistributionData[0]
    );

    expect(labels('.tier-segment')).toEqual([
      'Nov-21, Classic: 10 members',
      'Dec-21, Classic: 15 members',
    ]);
    expect(labels('.net-change-bar')).toEqual(['Dec-21: +5 members']);
    expect(component.currentMemberCount).toBe(14);
  });
});
