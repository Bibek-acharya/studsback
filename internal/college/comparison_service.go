package college

import "errors"

func (s *Service) CompareColleges(college1ID, college2ID int64) (*CollegeComparisonResponse, error) {
	college1, institution1, err := s.repo.FindForComparison(college1ID)
	if err != nil {
		return nil, errors.New("first college not found")
	}
	first, err := s.repo.BuildComparisonCollege(*college1, institution1)
	if err != nil {
		return nil, errors.New("failed to build first college comparison")
	}
	// The recommender's side panel shows one college in the comparison's shape.
	if college1ID == college2ID {
		return &CollegeComparisonResponse{College1: first, College2: first}, nil
	}

	college2, institution2, err := s.repo.FindForComparison(college2ID)
	if err != nil {
		return nil, errors.New("second college not found")
	}
	second, err := s.repo.BuildComparisonCollege(*college2, institution2)
	if err != nil {
		return nil, errors.New("failed to build second college comparison")
	}
	return &CollegeComparisonResponse{College1: first, College2: second}, nil
}
